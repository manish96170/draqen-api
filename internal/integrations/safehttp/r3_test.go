package safehttp

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func gz(b []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return buf.Bytes()
}

func TestR3RepeatedGzipFieldsNeverBypassTheCap(t *testing.T) {
	bomb := gz(gz(bytes.Repeat([]byte("a"), MaxResponseBytes+4096)))
	for _, fields := range [][]string{{"gzip", "gzip"}, {"GZIP", "gzip"}, {"gzip", "identity"}, {"identity", "gzip"}, {"gzip, gzip"}} {
		r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			for _, f := range fields {
				w.Header().Add("Content-Encoding", f)
			}
			_, _ = w.Write(bomb)
		}), nil)
		if resp, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrEncoding) {
			if err == nil {
				_ = resp.Body.Close()
			}
			t.Errorf("%q = %v, want ErrEncoding", fields, err)
		}
	}
}

func TestR3GateNeverEvictsALiveGate(t *testing.T) {
	clk := clock.Fake(t0)
	g := newRetryGate(clk)
	h := http.Header{"Retry-After": {"10"}}
	for i := 0; i < maxGateHosts; i++ {
		g.note(fmt.Sprintf("h%d.example.com", i), 429, h)
	}
	g.note("h0.example.com", 302, h) // refresh of a known host at capacity
	g.note("extra.example.com", 302, h)
	for i := 0; i < maxGateHosts; i++ {
		if host := fmt.Sprintf("h%d.example.com", i); g.check(host) == nil {
			t.Fatalf("%s lost its live gate to a later host", host)
		}
	}
	for _, host := range []string{"h0.example.com", "h1.example.com", "extra.example.com", "never-seen.example.com"} {
		if err := g.check(host); !errors.Is(err, ErrRetryAfter) {
			t.Errorf("%s = %v, want gated while 256 gates are live", host, err)
		}
	}
	if len(g.until) > maxGateHosts {
		t.Fatalf("map grew to %d", len(g.until))
	}
	clk.Advance(10 * time.Second)
	for _, host := range []string{"h0.example.com", "never-seen.example.com", "extra.example.com"} {
		if err := g.check(host); err != nil {
			t.Errorf("%s still gated after the wait: %v", host, err)
		}
	}
}

func TestR3RequestsAlwaysAskForIdentity(t *testing.T) {
	var seen []string
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen = append(seen, req.Header.Get("Accept-Encoding"))
		ok(w, req)
	}), nil)
	for _, ae := range []string{"", "gzip", "br, gzip"} {
		req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
		if ae != "" {
			req.Header.Set("Accept-Encoding", ae)
		}
		resp, err := r.cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	for i, v := range seen {
		if v != "identity" {
			t.Errorf("request %d sent Accept-Encoding %q", i, v)
		}
	}
	if r.cl.tr.DisableCompression != true {
		t.Error("transport decompression is on")
	}
}
