package safehttp

import (
	"net/netip"
	"net/url"
	"testing"
)

// FuzzCheckHost runs on its committed seeds in CI; the invariant is that an accepted host is never a blocked address.
func FuzzCheckHost(f *testing.F) {
	for _, s := range append(append([]string{}, blockedHosts...), allowedHosts...) {
		f.Add(s)
	}
	p := Policy{}
	f.Fuzz(func(t *testing.T, h string) {
		if p.CheckHost(h) != nil {
			return
		}
		_, ip, err := classifyHost(h)
		if err != nil {
			t.Fatalf("accepted %q but classify fails: %v", h, err)
		}
		if ip.IsValid() && p.CheckIP(ip) != nil {
			t.Fatalf("accepted %q resolving to blocked %v", h, ip)
		}
		if ip.IsValid() && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified()) {
			t.Fatalf("accepted %q = %v", h, ip)
		}
	})
}

func FuzzCheckURL(f *testing.F) {
	for _, s := range []string{"https://example.com/", "https://u@127.0.0.1/", "https://[::1]:443/", "https://0x7f.1/", "https://example.com:8443/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		host, err := checkURL(Policy{}, u, ports443)
		if err != nil {
			return
		}
		if u.Scheme != "https" || u.User != nil || host == "" {
			t.Fatalf("accepted %q", raw)
		}
		if ip, perr := netip.ParseAddr(host); perr == nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
			t.Fatalf("accepted %q", raw)
		}
	})
}
