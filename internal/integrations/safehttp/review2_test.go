package safehttp

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// newTLS11Rig serves TLS 1.0-1.1 only on loopback; the dial hook sends every pinned address there.
func newTLS11Rig(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(ok))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	c, err := newWith(Config{CAPEM: certPEM(srv), Resolver: &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}}}, dial)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestReviewDialAndResolverErrorsAreRedacted(t *testing.T) {
	dial := func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.23.45.67"), Port: 443}, Err: errors.New("refused")}
	}
	c, _ := newWith(Config{AllowCIDRs: []string{"10.0.0.0/8"}, Resolver: &seqResolver{answers: [][]netip.Addr{ips("10.23.45.67")}}}, dial)
	req, _ := http.NewRequest(http.MethodGet, "https://git.example.com/", nil)
	_, err := c.Do(req)
	if err == nil || strings.Contains(err.Error(), "10.23.45.67") {
		t.Errorf("dial error leaks the peer: %v", err)
	}
	c, _ = newWith(Config{Resolver: errDialRes{}}, dial)
	_, err = c.Do(req)
	if err == nil || strings.Contains(err.Error(), "internal-dns-secret") || strings.Contains(err.Error(), "10.9.9.9") {
		t.Errorf("resolver error leaks: %v", err)
	}
}

func TestReviewTLSVersionErrorTyped(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if _, err := newTLS11Rig(t).Do(req); !errors.Is(err, ErrTLSFailed) {
		t.Fatalf("protocol-version failure = %v, want ErrTLSFailed", err)
	}
}

func TestTLSFailureReasonsCarryNoPeerDetail(t *testing.T) {
	r := newRig(t, http.HandlerFunc(ok), func(c *Config) { c.CAPEM = nil })
	_, err := r.get(t, "https://example.com/")
	if !errors.Is(err, ErrTLSFailed) || strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "x509:") {
		t.Fatalf("got %v", err)
	}
}

func TestHTTP2StillNegotiated(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(ok))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	c, err := newWith(Config{CAPEM: certPEM(srv), Resolver: &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}}}, dial)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	resp, err := c.Do(req)
	if err != nil || resp.ProtoMajor != 2 {
		t.Fatalf("proto %v err %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestUnsolicitedContentEncodingIsRefused(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write([]byte("xx"))
	}), nil)
	if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrEncoding) {
		t.Fatalf("got %v, want ErrEncoding", err)
	}
}

func TestRedirectFollowedAfterRetryAfterElapsed(t *testing.T) {
	var first atomic.Bool
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/next" {
			ok(w, req)
			return
		}
		if first.CompareAndSwap(false, true) {
			w.Header().Set("Retry-After", "10")
		}
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusFound)
	}), nil)
	var ra *RetryAfterError
	if _, err := r.get(t, "https://example.com/"); !errors.As(err, &ra) {
		t.Fatalf("got %v, want RetryAfterError", err)
	}
	r.clk.Advance(10 * time.Second)
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		t.Fatalf("after the wait: %v", err)
	}
	_ = resp.Body.Close()
}

func TestBodylessStatusesIgnoreDeclaredLength(t *testing.T) {
	for _, c := range []struct {
		m string
		s int
	}{{"HEAD", 200}, {"GET", 204}, {"GET", 304}} {
		if hasBody(c.m, c.s) {
			t.Errorf("%s %d reported as having a body", c.m, c.s)
		}
	}
	if !hasBody("GET", 200) || !hasBody("POST", 201) {
		t.Error("normal responses lost their cap")
	}
}
