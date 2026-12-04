package safehttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
)

// dialTLS dials through the pinning dialer and performs the handshake itself, so every handshake failure is classified
// at the TLS boundary (ErrTLSFailed) with a fixed reason and none of the peer's address or certificate text.
func (c *Client) dialTLS(ctx context.Context, network, addr string) (net.Conn, error) {
	raw, err := c.d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	host, _, _ := net.SplitHostPort(addr)
	cfg := c.tlsCfg.Clone()
	cfg.ServerName = host
	tc := tls.Client(raw, cfg)
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		if reason := failReason(err); reason == "timeout" || reason == "canceled" {
			return nil, transport(reason)
		}
		return nil, fmt.Errorf("%w: %s", ErrTLSFailed, tlsReason(err))
	}
	return tc, nil
}

func tlsReason(err error) string {
	var ua x509.UnknownAuthorityError
	var he x509.HostnameError
	var ci x509.CertificateInvalidError
	var cv *tls.CertificateVerificationError
	var ae tls.AlertError
	switch {
	case errors.As(err, &ua):
		return "unknown certificate authority"
	case errors.As(err, &he):
		return "certificate name mismatch"
	case errors.As(err, &ci), errors.As(err, &cv):
		return "certificate not valid"
	case errors.As(err, &ae):
		return "handshake rejected by peer"
	}
	return "handshake failed"
}

// failReason reduces any transport error to a fixed word.
func failReason(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	}
	return "connect"
}
