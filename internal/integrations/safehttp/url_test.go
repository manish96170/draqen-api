package safehttp

import (
	"errors"
	"net/url"
	"testing"
)

var ports443 = map[string]bool{"443": true}

func TestCheckURLRejects(t *testing.T) {
	p := mustPolicy(t)
	for _, raw := range []string{
		"http://example.com/", "ftp://example.com/", "//example.com/", "https:///x", "https://",
		"https://user@example.com/", "https://user:pw@example.com/", "https://example.com@169.254.169.254/", "https://:@example.com/",
		"https://example.com:8443/", "https://example.com:80/", "https://example.com:0/", "https://169.254.169.254/latest/meta-data/",
		"https://[::ffff:169.254.169.254]/", "https://2852039166/", "https://0xa9fea9fe/", "https://localhost/", "https://127.1/",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if _, err := checkURL(p, u, ports443); !errors.Is(err, ErrHostBlocked) {
			t.Errorf("checkURL(%q) = %v, want ErrHostBlocked", raw, err)
		}
	}
	if _, err := checkURL(p, nil, ports443); !errors.Is(err, ErrHostBlocked) {
		t.Errorf("nil URL = %v", err)
	}
}

func TestCheckURLAccepts(t *testing.T) {
	p := mustPolicy(t)
	for raw, host := range map[string]string{
		"https://example.com/a?b=c":      "example.com",
		"https://Example.COM:443/":       "example.com",
		"https://example.com./":          "example.com",
		"https://[2001:db8::1]/":         "2001:db8::1",
		"https://192.0.2.10:443/x#frag":  "192.0.2.10",
		"https://api.example.com/@x/y:z": "api.example.com",
	} {
		u, _ := url.Parse(raw)
		got, err := checkURL(p, u, ports443)
		if err != nil || got != host {
			t.Errorf("checkURL(%q) = %q, %v; want %q", raw, got, err, host)
		}
	}
	u, _ := url.Parse("https://example.com:8443/")
	if _, err := checkURL(p, u, map[string]bool{"443": true, "8443": true}); err != nil {
		t.Errorf("configured port refused: %v", err)
	}
}
