package safehttp

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

const maxCAPEM = 64 << 10

// poolWithCA returns a copy of the system pool with the caller's CA certificates appended. The input must be only
// well-formed CERTIFICATE blocks.
func poolWithCA(in []byte, system func() (*x509.CertPool, error)) (*x509.CertPool, error) {
	if len(in) > maxCAPEM {
		return nil, errors.New("safehttp: CA bundle too large")
	}
	base, err := system()
	if err != nil {
		return nil, fmt.Errorf("safehttp: system roots: %w", err)
	}
	pool := base.Clone()
	n := 0
	for rest := in; strings.TrimSpace(string(rest)) != ""; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil || b.Type != "CERTIFICATE" {
			return nil, errors.New("safehttp: CA bundle holds something other than certificates")
		}
		cert, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("safehttp: CA certificate: %w", err)
		}
		pool.AddCert(cert)
		n++
	}
	if n == 0 {
		return nil, errors.New("safehttp: CA bundle is empty")
	}
	return pool, nil
}

func isTLSError(err error) bool {
	var ua x509.UnknownAuthorityError
	var he x509.HostnameError
	var ci x509.CertificateInvalidError
	var cv *tls.CertificateVerificationError
	var rh tls.RecordHeaderError
	var al tls.AlertError
	return errors.As(err, &ua) || errors.As(err, &he) || errors.As(err, &ci) || errors.As(err, &cv) ||
		errors.As(err, &rh) || errors.As(err, &al)
}
