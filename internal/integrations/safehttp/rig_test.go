package safehttp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var t0 = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

type rig struct {
	srv   *httptest.Server
	cl    *Client
	clk   *clock.FakeClock
	res   *seqResolver
	dials atomic.Int32
}

// newRig starts a TLS server on loopback and a Client whose dialer connects every pinned address to it.
func newRig(t *testing.T, h http.Handler, mut func(*Config)) *rig {
	t.Helper()
	r := &rig{srv: httptest.NewTLSServer(h), clk: clock.Fake(t0), res: &seqResolver{answers: [][]netip.Addr{ips("192.0.2.10")}}}
	t.Cleanup(r.srv.Close)
	cfg := Config{Clock: r.clk, Resolver: r.res, CAPEM: certPEM(r.srv)}
	if mut != nil {
		mut(&cfg)
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		r.dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "tcp", r.srv.Listener.Addr().String())
	}
	cl, err := newWith(cfg, dial)
	if err != nil {
		t.Fatal(err)
	}
	r.cl = cl
	t.Cleanup(cl.Close)
	return r
}

func certPEM(s *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
}

func (r *rig) get(t *testing.T, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r.cl.Do(req)
}

// otherCA returns a CA certificate that differs from the httptest one.
func otherCA(t *testing.T) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "test other ca"}, NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
