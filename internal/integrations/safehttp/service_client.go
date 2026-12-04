// Package safehttp is the only outbound HTTP path of the integrations module (F20 RULE-5): https only, SSRF guard,
// address pinning, bounded redirects, timeout and size caps, per-integration CA, Retry-After and a circuit breaker.
//
// F20 names no exported signatures for this package; every exported identifier here is unapproved (owner question).
//
// The allow-list (`integrations.private_host_cidrs`) can unblock RFC 1918 and ULA ranges only. Loopback, link-local,
// multicast, shared, reserved and cloud-metadata ranges are denied in every configuration (deny by default).
package safehttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const (
	maxRedirects   = 3
	maxTimeout     = 10 * time.Second
	maxHeaderBytes = 64 << 10
)

// Config is built per integration by the caller; nothing here reads settings.
type Config struct {
	AllowCIDRs []string // `integrations.private_host_cidrs`; RFC 1918 and ULA ranges only
	Ports      []int    // allowed destination ports; default 443
	CAPEM      []byte   // optional per-integration CA bundle, appended to the system pool
	Timeout    time.Duration
	Clock      clock.Clock
	Resolver   Resolver
}

// Client is safe for concurrent use; one per integration, because the breaker and Retry-After state are per client.
type Client struct {
	hc     *http.Client
	tr     *http.Transport
	policy Policy
	ports  map[string]bool
	br     *breaker
	rg     *retryGate
}

func New(cfg Config) (*Client, error) { return newWith(cfg, nil) }

func newWith(cfg Config, dial dialFunc) (*Client, error) {
	pol, err := NewPolicy(cfg.AllowCIDRs)
	if err != nil {
		return nil, err
	}
	ports := map[string]bool{"443": true}
	if len(cfg.Ports) > 0 {
		ports = map[string]bool{}
		for _, p := range cfg.Ports {
			if p < 1 || p > 65535 {
				return nil, fmt.Errorf("safehttp: bad port %d", p)
			}
			ports[fmt.Sprint(p)] = true
		}
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = maxTimeout
	}
	if timeout < 0 || timeout > maxTimeout {
		return nil, errors.New("safehttp: timeout must be in (0, 10s]")
	}
	clk := cfg.Clock
	if clk == nil {
		clk = clock.System()
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(cfg.CAPEM) > 0 {
		if tlsCfg.RootCAs, err = poolWithCA(cfg.CAPEM, x509.SystemCertPool); err != nil {
			return nil, err
		}
	}
	d := newDialer(pol, cfg.Resolver, ports, dial)
	tr := &http.Transport{
		DialContext: d.DialContext, TLSClientConfig: tlsCfg, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: timeout, MaxResponseHeaderBytes: maxHeaderBytes,
		IdleConnTimeout: 30 * time.Second, MaxIdleConns: 16, MaxIdleConnsPerHost: 4,
	}
	c := &Client{tr: tr, policy: pol, ports: ports, br: newBreaker(clk), rg: newRetryGate(clk)}
	c.hc = &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: c.checkRedirect}
	return c, nil
}

func (c *Client) Close() { c.tr.CloseIdleConnections() }

// Do sends req. Errors carry ErrHostBlocked, ErrTLSFailed, ErrBreakerOpen, ErrRetryAfter, ErrTooManyRedirects or
// ErrResponseTooLarge where they apply; the URL is stripped from transport errors so tokens in queries do not leak.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, blocked("no request")
	}
	host, err := checkURL(c.policy, req.URL, c.ports)
	if err != nil {
		return nil, err
	}
	if req.Host != "" && !strings.EqualFold(req.Host, req.URL.Host) {
		return nil, blocked("host override")
	}
	if err := c.rg.check(host); err != nil {
		return nil, err
	}
	if err := c.br.allow(); err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, c.failed(req.Context(), err)
	}
	c.rg.note(host, resp.StatusCode, resp.Header)
	c.br.record(resp.StatusCode < http.StatusInternalServerError)
	if resp.ContentLength > MaxResponseBytes {
		_ = resp.Body.Close()
		return nil, ErrResponseTooLarge
	}
	resp.Body = limitBody(resp.Body, MaxResponseBytes)
	return resp, nil
}

func (c *Client) failed(ctx context.Context, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	switch {
	case errors.Is(err, ErrHostBlocked), errors.Is(err, ErrTooManyRedirects), ctx.Err() != nil:
		c.br.skip()
	case isTLSError(err):
		c.br.record(false)
		return fmt.Errorf("%w: %v", ErrTLSFailed, err)
	default:
		c.br.record(false)
	}
	return err
}
