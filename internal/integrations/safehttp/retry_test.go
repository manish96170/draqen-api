package safehttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestParseRetryAfter(t *testing.T) {
	now := t0
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"10", 10 * time.Second, true}, {"0", 0, true}, {" 7 ", 7 * time.Second, true},
		{"-1", 0, false}, {"abc", 0, false}, {"", 0, false}, {"1.5", 0, false},
		{"99999999999999999999", MaxRetryAfter, true}, {"999999999999999999999999999", MaxRetryAfter, true},
		{"86400", MaxRetryAfter, true},
		{now.Add(20 * time.Second).Format(http.TimeFormat), 20 * time.Second, true},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0, true},
	}
	for _, c := range cases {
		got, ok := parseRetryAfter(c.in, now)
		if got != c.want || ok != c.ok {
			t.Errorf("parseRetryAfter(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestRetryGateBoundarySecond(t *testing.T) {
	clk := clock.Fake(t0)
	g := newRetryGate(clk)
	h := http.Header{"Retry-After": {"10"}}
	g.note("example.com", http.StatusTooManyRequests, h)
	clk.Advance(10*time.Second - time.Nanosecond)
	var ra *RetryAfterError
	if err := g.check("example.com"); !errors.As(err, &ra) || !errors.Is(err, ErrRetryAfter) || !ra.Until.Equal(t0.Add(10*time.Second)) {
		t.Fatalf("1ns early = %v", err)
	}
	if err := g.check("other.example.com"); err != nil {
		t.Fatalf("other host gated: %v", err)
	}
	clk.Advance(time.Nanosecond)
	if err := g.check("example.com"); err != nil {
		t.Fatalf("at the boundary second = %v, want allowed", err)
	}
}

func TestRetryGateIgnoresOtherStatuses(t *testing.T) {
	g := newRetryGate(clock.Fake(t0))
	g.note("example.com", http.StatusOK, http.Header{"Retry-After": {"60"}})
	g.note("example.com", http.StatusTooManyRequests, http.Header{})
	if err := g.check("example.com"); err != nil {
		t.Fatalf("gated without cause: %v", err)
	}
	g.note("example.com", http.StatusServiceUnavailable, http.Header{"Retry-After": {"5"}})
	if g.check("example.com") == nil {
		t.Fatal("503 Retry-After ignored")
	}
}

func TestRetryGateBoundsItsMap(t *testing.T) {
	g := newRetryGate(clock.Fake(t0))
	for i := 0; i < 5*maxGateHosts; i++ {
		g.note(string(rune('a'+i%26))+httptest.DefaultRemoteAddr+string(rune(i)), 429, http.Header{"Retry-After": {"60"}})
	}
	if len(g.until) > maxGateHosts {
		t.Fatalf("map grew to %d", len(g.until))
	}
}

func TestClientHonoursRetryAfterWithoutSending(t *testing.T) {
	var hits atomic.Int32
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "10")
		w.WriteHeader(http.StatusTooManyRequests)
	}), nil)
	resp, err := r.get(t, "https://example.com/")
	if err != nil || resp.StatusCode != 429 {
		t.Fatalf("first call: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	if _, err = r.get(t, "https://example.com/"); !errors.Is(err, ErrRetryAfter) {
		t.Fatalf("second call = %v, want ErrRetryAfter", err)
	}
	if hits.Load() != 1 {
		t.Fatal("request sent during Retry-After")
	}
	r.clk.Advance(10 * time.Second)
	resp, err = r.get(t, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if hits.Load() != 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}
