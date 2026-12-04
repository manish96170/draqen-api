package safehttp

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ok(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }

func TestCustomCAWorksAndSystemPoolAloneFails(t *testing.T) {
	r := newRig(t, http.HandlerFunc(ok), nil)
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "ok" {
		t.Fatalf("body %q", b)
	}
	noCA := newRig(t, http.HandlerFunc(ok), func(c *Config) { c.CAPEM = nil })
	_, err = noCA.get(t, "https://example.com/")
	if !errors.Is(err, ErrTLSFailed) || Code(err) != CodeTLSFailed {
		t.Fatalf("untrusted cert = %v, want ErrTLSFailed", err)
	}
	_, err = r.get(t, "https://other.example.net/")
	if !errors.Is(err, ErrTLSFailed) {
		t.Fatalf("name mismatch = %v, want ErrTLSFailed", err)
	}
}

func TestDoRefusesBeforeAnyDial(t *testing.T) {
	r := newRig(t, http.HandlerFunc(ok), nil)
	for _, u := range []string{"http://example.com/", "https://u@example.com/", "https://169.254.169.254/", "https://example.com:8443/", "https://[::ffff:169.254.169.254]/", "https://2852039166/"} {
		if _, err := r.get(t, u); !errors.Is(err, ErrHostBlocked) || Code(err) != CodeHostBlocked {
			t.Errorf("%s = %v, want ErrHostBlocked", u, err)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	req.Host = "evil.example.net"
	if _, err := r.cl.Do(req); !errors.Is(err, ErrHostBlocked) {
		t.Errorf("Host override = %v, want ErrHostBlocked", err)
	}
	if _, err := r.cl.Do(nil); err == nil {
		t.Error("nil request accepted")
	}
	if r.dials.Load() != 0 || r.res.calls != 0 {
		t.Fatalf("dials %d lookups %d", r.dials.Load(), r.res.calls)
	}
}

func TestRedirectToPrivateTargetIsBlocked(t *testing.T) {
	for _, loc := range []string{"https://169.254.169.254/latest", "https://[::ffff:169.254.169.254]/", "https://127.0.0.1/", "https://other.example.com/", "http://example.com/x", "https://user@example.com/", "https://example.com:8443/"} {
		var hits atomic.Int32
		r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusFound)
		}), nil)
		_, err := r.get(t, "https://example.com/")
		if !errors.Is(err, ErrHostBlocked) {
			t.Errorf("redirect to %s = %v, want ErrHostBlocked", loc, err)
		}
		if hits.Load() != 1 || r.dials.Load() != 1 {
			t.Errorf("redirect to %s: hits %d dials %d", loc, hits.Load(), r.dials.Load())
		}
	}
}

func TestRedirectToAnotherAllowedPortIsBlocked(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://example.com:8443/")
		w.WriteHeader(http.StatusFound)
	}), func(c *Config) { c.Ports = []int{443, 8443} })
	if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrHostBlocked) {
		t.Fatalf("got %v, want ErrHostBlocked", err)
	}
}

func TestRedirectRebindingOnSameHostIsBlocked(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Connection", "close")
		http.Redirect(w, req, "/next", http.StatusFound)
	}), nil)
	r.res.answers = [][]netip.Addr{ips("192.0.2.10"), ips("169.254.169.254")}
	if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrHostBlocked) {
		t.Fatalf("got %v, want ErrHostBlocked", err)
	}
	if r.dials.Load() != 1 {
		t.Fatalf("dials = %d, the private address was dialed", r.dials.Load())
	}
}

func chain(n int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		i, _ := strconv.Atoi(strings.TrimPrefix(req.URL.Path, "/r/"))
		if i < n {
			http.Redirect(w, req, fmt.Sprintf("/r/%d", i+1), http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "end")
	})
}

func TestAtMostThreeRedirects(t *testing.T) {
	r := newRig(t, chain(3), nil)
	resp, err := r.get(t, "https://example.com/r/0")
	if err != nil {
		t.Fatalf("3 redirects refused: %v", err)
	}
	_ = resp.Body.Close()
	r = newRig(t, chain(4), nil)
	if _, err = r.get(t, "https://example.com/r/0"); !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("4 redirects = %v, want ErrTooManyRedirects", err)
	}
}

func TestTimeoutIsAtMostTenSeconds(t *testing.T) {
	if _, err := New(Config{Timeout: 11 * time.Second}); err == nil {
		t.Error("timeout above 10 s accepted")
	}
	c, err := New(Config{})
	if err != nil || c.hc.Timeout != 10*time.Second {
		t.Fatalf("default timeout = %v, %v", c.hc.Timeout, err)
	}
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { time.Sleep(400 * time.Millisecond); ok(w, nil) }), func(c *Config) { c.Timeout = 50 * time.Millisecond })
	if _, err := r.get(t, "https://example.com/"); err == nil {
		t.Fatal("slow server not cut off")
	}
}

func TestNewRefusesBadConfig(t *testing.T) {
	for _, c := range []Config{{AllowCIDRs: []string{"0.0.0.0/0"}}, {CAPEM: []byte("junk")}, {Ports: []int{0}}, {Ports: []int{70000}}} {
		if _, err := New(c); err == nil {
			t.Errorf("New(%+v) accepted", c)
		}
	}
}
