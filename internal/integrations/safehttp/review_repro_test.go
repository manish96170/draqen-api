package safehttp

import (
	"compress/gzip"
	"context"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReviewExplicitGzipDecodedCap(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte(strings.Repeat("a", 2*MaxResponseBytes)))
		_ = zw.Close()
	}), nil)
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := r.cl.Do(req)
	if errors.Is(err, ErrEncoding) {
		return // a server that gzips regardless is refused; nothing is decoded behind the cap
	}
	if err != nil {
		t.Fatalf("explicit Accept-Encoding broke the request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var rd io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, zerr := gzip.NewReader(resp.Body)
		if zerr != nil {
			return
		}
		rd = zr
	}
	if _, err := io.Copy(io.Discard, rd); err == nil {
		t.Fatal("decoded body above the cap was delivered without error")
	}
}

func TestReviewStaleCompletionDoesNotCloseHalfOpen(t *testing.T) {
	clk := clock.Fake(t0)
	b := newBreaker(clk)
	a, _ := b.allow() // call A admitted while closed
	for i := 0; i < 5; i++ {
		tk, _ := b.allow()
		b.record(tk, false)
	}
	clk.Advance(30 * time.Second)
	probe, err := b.allow()
	if err != nil || !probe.probe {
		t.Fatalf("probe not admitted: %v", err)
	}
	b.record(a, true) // stale success of call A
	if _, err := b.allow(); err == nil {
		t.Fatal("a stale completion closed the half-open circuit while the probe is running")
	}
}

type errDialRes struct{}

func (errDialRes) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return nil, errors.New("lookup internal-dns-secret.corp: no such host via 10.9.9.9:53")
}

func TestReviewRetryAfterOnRedirect(t *testing.T) {
	var hits atomic.Int32
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusFound)
	}), nil)
	_, _ = r.get(t, "https://example.com/")
	if hits.Load() != 1 {
		t.Fatalf("hits = %d: the redirect was followed inside Retry-After", hits.Load())
	}
}

func TestReviewHeadRepresentationLengthNotBody(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "3000000")
	}), nil)
	req, _ := http.NewRequest(http.MethodHead, "https://example.com/", nil)
	resp, err := r.cl.Do(req)
	if err != nil {
		t.Fatalf("bodyless HEAD refused: %v", err)
	}
	_ = resp.Body.Close()
}

func TestReviewHugeRetryAfterIsCapped(t *testing.T) {
	d, ok := parseRetryAfter("999999999999999999999999999", t0)
	if !ok || d != MaxRetryAfter {
		t.Fatalf("got %v, %v", d, ok)
	}
}

func TestStaleFailureAndSkipDoNotMoveHalfOpen(t *testing.T) {
	clk := clock.Fake(t0)
	b := newBreaker(clk)
	a, _ := b.allow()
	for i := 0; i < 5; i++ {
		tk, _ := b.allow()
		b.record(tk, false)
	}
	clk.Advance(30 * time.Second)
	probe, _ := b.allow()
	b.record(a, false)
	b.skip(a)
	if _, err := b.allow(); err == nil {
		t.Fatal("stale completion released the probe slot")
	}
	b.skip(probe)
	if _, err := b.allow(); err != nil {
		t.Fatalf("a skipped probe must allow the next one: %v", err)
	}
}
