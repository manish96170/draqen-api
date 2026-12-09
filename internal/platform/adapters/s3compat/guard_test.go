package s3compat

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"syscall"
	"testing"
)

func TestDialControlBlocksMetadataAddresses(t *testing.T) {
	blocked := []string{"169.254.169.254:80", "[fe80::1]:80", "[fd00:ec2::254]:80", "[::ffff:169.254.169.254]:80", "100.100.100.200:80",
		"168.63.129.16:80", "[64:ff9b::a9fe:a9fe]:80", "[64:ff9b::6464:64c8]:80", "[64:ff9b::a83f:8110]:80", "169.254.1.1:80", "[ff02::1]:80"}
	for _, a := range blocked {
		if err := dialControl("tcp", a, nil); !errors.Is(err, syscall.EACCES) {
			t.Errorf("%s: %v", a, err)
		}
	}
	for _, a := range []string{"127.0.0.1:9000", "[::1]:9000", "203.0.113.5:443", "[64:ff9b::cb00:7105]:443", "[2001:db8::1]:443"} {
		if err := dialControl("tcp", a, nil); err != nil {
			t.Errorf("%s must pass: %v", a, err)
		}
	}
	if dialControl("tcp", "not-an-address", nil) == nil {
		t.Error("an unparsable address must be refused")
	}
	for _, a := range []string{"169.254.169.254", "fe80::1", "fd00:ec2::254", "::ffff:169.254.169.254", "100.100.100.200", "168.63.129.16", "64:ff9b::a9fe:a9fe"} {
		if !blockedHost(a) || !blockedAddr(netip.MustParseAddr(a)) {
			t.Errorf("%s not blocked", a)
		}
	}
}

// TestGuardedClientRebinding makes a host name resolve to a chosen address (the pin seam) and checks the dial guard, not the endpoint
// validation, decides: a name that resolves to a blocked address is refused although a listener answers there, a name that resolves to the
// loopback listener works, and AllowLinkLocal lifts the guard.
func TestGuardedClientRebinding(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	defer ts.Close()
	port := ":" + strconv.Itoa(ts.Listener.Addr().(*net.TCPAddr).Port)
	pin := func(to string) func(string) (string, bool) {
		return func(h string) (string, bool) { return to, h == "store.test" }
	}
	get := func(c *http.Client) error {
		resp, err := c.Get("http://store.test" + port + "/")
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	// The listener is on loopback; "blocked" is simulated by a link-local pin, which nothing listens on: the refusal must be EACCES, not a
	// timeout or a refused connection.
	if err := get(guardedClientWith(false, pin("169.254.169.254"))); !errors.Is(err, syscall.EACCES) {
		t.Errorf("rebinding to a metadata address: %v", err)
	}
	if err := get(guardedClientWith(false, pin("127.0.0.1"))); err != nil || hits != 1 {
		t.Errorf("loopback name: %v hits=%d", err, hits)
	}
	if err := get(guardedClientWith(true, pin("169.254.169.254"))); errors.Is(err, syscall.EACCES) {
		t.Errorf("AllowLinkLocal must lift the guard: %v", err)
	}
}

func TestTransportHasNoProxyAndNoRedirects(t *testing.T) {
	c := guardedClient(false)
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatalf("transport %T proxy set", c.Transport)
	}
	if c.CheckRedirect == nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Error("redirects must not be followed")
	}
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if guardedClient(false).Transport.(*http.Transport).Proxy != nil {
		t.Error("a proxy from the environment is used")
	}
}
