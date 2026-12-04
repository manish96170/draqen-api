package safehttp

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestBlockedRedirectDoesNotCountAsFailure(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/ok" {
			ok(w, req)
			return
		}
		w.Header().Set("Location", "https://169.254.169.254/")
		w.WriteHeader(http.StatusFound)
	}), nil)
	for i := 0; i < 10; i++ {
		if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrHostBlocked) {
			t.Fatalf("call %d = %v", i, err)
		}
	}
	resp, err := r.get(t, "https://example.com/ok")
	if err != nil {
		t.Fatalf("breaker tripped by blocked redirects: %v", err)
	}
	_ = resp.Body.Close()
}

func TestErrorsNeverCarryTheRequestURL(t *testing.T) {
	const marker = "SECRET-MARKER-9f3a"
	q := "/?token=" + marker
	noCA := newRig(t, http.HandlerFunc(ok), func(c *Config) { c.CAPEM = nil })
	redir := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://169.254.169.254/?token="+marker)
		w.WriteHeader(http.StatusFound)
	}), nil)
	for name, f := range map[string]func() error{
		"tls":      func() error { _, err := noCA.get(t, "https://example.com"+q); return err },
		"redirect": func() error { _, err := redir.get(t, "https://example.com"+q); return err },
		"blocked":  func() error { _, err := redir.get(t, "https://169.254.169.254"+q); return err },
		"userinfo": func() error { _, err := redir.get(t, "https://u:"+marker+"@example.com/"); return err },
	} {
		err := f()
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
