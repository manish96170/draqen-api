package safehttp

import (
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPoolWithCAAppendsToSystemPool(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	other := otherCA(t)
	sys := x509.NewCertPool()
	sys.AddCert(other)
	called := 0
	pool, err := poolWithCA(certPEM(srv), func() (*x509.CertPool, error) { called++; return sys, nil })
	if err != nil || called != 1 {
		t.Fatalf("%v, system pool calls %d", err, called)
	}
	if _, err := srv.Certificate().Verify(x509.VerifyOptions{Roots: pool, DNSName: "example.com"}); err != nil {
		t.Fatalf("custom CA not trusted: %v", err)
	}
	if _, err := other.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: t0}); err != nil {
		t.Fatalf("system roots dropped: %v", err)
	}
	if _, err := srv.Certificate().Verify(x509.VerifyOptions{Roots: sys, DNSName: "example.com"}); err == nil {
		t.Fatal("the shared system pool was modified")
	}
}

func TestPoolWithCARefusals(t *testing.T) {
	sys := func() (*x509.CertPool, error) { return x509.NewCertPool(), nil }
	garbage := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a cert")})
	for name, in := range map[string][]byte{"junk": []byte("junk"), "badder": garbage, "key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1}}), "huge": []byte(strings.Repeat("A", maxCAPEM+1))} {
		if _, err := poolWithCA(in, sys); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestNoInsecureSkipVerifyInSource(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	needle := "Insecure" + "SkipVerify"
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), needle) {
			t.Errorf("%s mentions %s", f, needle)
		}
	}
	if len(files) < 5 {
		t.Fatalf("scan saw %d files", len(files))
	}
}

func TestTLSConfigFloor(t *testing.T) {
	c, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if c.tr.TLSClientConfig.MinVersion < 0x0303 || c.tr.TLSClientConfig.InsecureSkipVerify || c.tr.Proxy != nil {
		t.Fatalf("weak transport: %+v proxy %v", c.tr.TLSClientConfig, c.tr.Proxy != nil)
	}
}
