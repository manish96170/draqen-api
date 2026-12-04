package safehttp

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func fail(t *testing.T, b *breaker, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := b.allow(); err != nil {
			t.Fatalf("allow before failure %d: %v", i, err)
		}
		b.record(false)
	}
}

func TestBreakerOpensOnFifthFailureInWindow(t *testing.T) {
	clk := clock.Fake(t0)
	b := newBreaker(clk)
	fail(t, b, 4)
	if err := b.allow(); err != nil {
		t.Fatalf("open after 4 failures: %v", err)
	}
	b.record(false)
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("after 5 failures = %v, want ErrBreakerOpen", err)
	}
}

func TestBreakerWindowBoundarySecond(t *testing.T) {
	clk := clock.Fake(t0)
	b := newBreaker(clk)
	fail(t, b, 1)
	clk.Advance(30*time.Second - time.Nanosecond)
	fail(t, b, 3)
	_ = b.allow()
	b.record(false)
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("5th failure 1ns inside the window = %v, want open", err)
	}
	clk2 := clock.Fake(t0)
	b2 := newBreaker(clk2)
	fail(t, b2, 1)
	clk2.Advance(30 * time.Second)
	fail(t, b2, 4)
	if err := b2.allow(); err != nil {
		t.Fatalf("first failure aged exactly 30 s still counted: %v", err)
	}
}

func TestBreakerCooldownAndProbe(t *testing.T) {
	clk := clock.Fake(t0)
	b := newBreaker(clk)
	fail(t, b, 5)
	clk.Advance(30*time.Second - time.Nanosecond)
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("1ns before cooldown end = %v", err)
	}
	clk.Advance(time.Nanosecond)
	if err := b.allow(); err != nil {
		t.Fatalf("probe at cooldown end refused: %v", err)
	}
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("second concurrent probe allowed: %v", err)
	}
	b.record(false)
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("failed probe did not reopen: %v", err)
	}
	clk.Advance(30 * time.Second)
	if err := b.allow(); err != nil {
		t.Fatal(err)
	}
	b.record(true)
	fail(t, b, 4)
	if err := b.allow(); err != nil {
		t.Fatalf("closed breaker kept old failures: %v", err)
	}
}

func TestBreakerSuccessDoesNotResetWindow(t *testing.T) {
	b := newBreaker(clock.Fake(t0))
	for i := 0; i < 4; i++ {
		_ = b.allow()
		b.record(false)
		_ = b.allow()
		b.record(true)
	}
	_ = b.allow()
	b.record(false)
	if err := b.allow(); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("interleaved successes hid 5 failures in 30 s: %v", err)
	}
}

func TestClientBreakerCountsServerFailuresOnly(t *testing.T) {
	var hits atomic.Int32
	status := http.StatusInternalServerError
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.WriteHeader(status) }), nil)
	status = http.StatusNotFound
	for i := 0; i < 8; i++ {
		resp, err := r.get(t, "https://example.com/")
		if err != nil {
			t.Fatalf("404 #%d tripped the breaker: %v", i, err)
		}
		_ = resp.Body.Close()
	}
	status = http.StatusInternalServerError
	for i := 0; i < 5; i++ {
		resp, err := r.get(t, "https://example.com/")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	before := hits.Load()
	if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("6th call = %v, want ErrBreakerOpen", err)
	}
	if hits.Load() != before {
		t.Fatal("request sent while the breaker is open")
	}
	r.clk.Advance(30 * time.Second)
	status = http.StatusOK
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		t.Fatalf("probe after cooldown: %v", err)
	}
	_ = resp.Body.Close()
}

func TestBlockedTargetDoesNotCountAsFailure(t *testing.T) {
	r := newRig(t, http.HandlerFunc(ok), nil)
	for i := 0; i < 10; i++ {
		_, _ = r.get(t, "https://169.254.169.254/")
	}
	if _, err := r.get(t, "https://example.com/"); err != nil {
		t.Fatalf("breaker tripped by blocked targets: %v", err)
	}
}
