package events

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func TestDetachedDedupeUnderConcurrency(t *testing.T) {
	resetDedupe(t)
	f := &fakeDB{}
	e := evt("issue.created", newID())
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = EmitDetached(ctxFor(ws1, deps()), f, e) }()
	}
	wg.Wait()
	if f.calls != 1 {
		t.Fatalf("%d transactions for one dedupe key", f.calls)
	}
}

func TestDetachedDedupeExpiresIsolatedAndReleasedOnFailure(t *testing.T) {
	resetDedupe(t)
	f, fc := &fakeDB{}, clock.Fake(at0)
	ctx := clock.WithContext(ctxFor(ws1, deps()), fc)
	e := evt("issue.created", newID())
	_ = EmitDetached(ctx, f, e)
	_ = EmitDetached(ctx, f, e)
	fc.Advance(dedupeTTL + time.Second)
	_ = EmitDetached(ctx, f, e)
	other := evt("issue.updated", e.Entity.ID)
	other.IdempotencyKey = e.IdempotencyKey
	_ = EmitDetached(ctx, f, other) // another type is not suppressed
	if f.calls != 3 {
		t.Fatalf("calls %d, want 3", f.calls)
	}
	bad, fail := evt("issue.created", newID()), &fakeDB{failOn: "outbox"}
	if EmitDetached(ctx, fail, bad) == nil || EmitDetached(ctx, f, bad) != nil || f.calls != 4 {
		t.Fatalf("a failed attempt must not suppress the retry (calls %d)", f.calls)
	}
}

func TestDetachedDedupeIsBounded(t *testing.T) {
	resetDedupe(t)
	f, fc := &fakeDB{}, clock.Fake(at0)
	ctx := clock.WithContext(ctxFor(ws1, deps()), fc)
	for i := 0; i < dedupeMax+50; i++ {
		_ = EmitDetached(ctx, f, evt("issue.created", newID()))
	}
	if n := len(dedupeSets().seen); n > dedupeMax {
		t.Fatalf("%d entries", n)
	}
	fc.Advance(dedupeTTL + time.Second)
	_ = EmitDetached(ctx, f, evt("issue.created", newID()))
	if n := len(dedupeSets().seen); n > 2 {
		t.Fatalf("expired entries kept: %d", n)
	}
}

func TestDetachedFailureLogCarriesTypeAndCodeOnly(t *testing.T) {
	resetDedupe(t)
	var buf bytes.Buffer
	obs.Configure(obs.Config{Out: &buf})
	t.Cleanup(func() { obs.Configure(obs.Config{}) })
	f := &fakeDB{failOn: "outbox"}
	e := evt("issue.created", newID())
	e.Payload = map[string]any{"v": 1, "title": "customer-text-marker"}
	err := EmitDetached(ctxFor(ws1, deps()), f, e)
	out := buf.String()
	if err == nil || !strings.Contains(out, "issue.created") || !strings.Contains(out, `"code":"db"`) || strings.Contains(out, "secret-marker-xyz") || strings.Contains(out, "customer-text-marker") {
		t.Fatalf("err %v log %q", err, out)
	}
	if EmitDetached(ctxFor(ws1, deps()), nil, e) == nil {
		t.Fatal("nil db accepted")
	}
}
