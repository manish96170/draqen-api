package events

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// fakeDB runs each WithTx on a fresh recording tx like the real one: pre-commit hooks, then (on success) the rows count as committed.
type fakeDB struct {
	db.DB
	mu        sync.Mutex
	calls     int32
	committed []*rec
	block     bool   // WithTx waits for ctx.Done (a hung database)
	failOn    string // statement kind the recording tx fails
	counter   int64
}

func (f *fakeDB) WithTx(ctx context.Context, _ db.TxOptions, fn func(context.Context, db.Tx) error) error {
	atomic.AddInt32(&f.calls, 1)
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	r := &rec{FailOn: f.failOn, Counter: &f.counter}
	ctx = db.WithTxInfo(ctx, db.TxInfo{Workspace: ws1, Q: r})
	if err := fn(ctx, r); err != nil {
		return err
	}
	if err := r.RunBeforeCommit(ctx); err != nil {
		return err
	}
	f.mu.Lock()
	f.committed = append(f.committed, r)
	f.mu.Unlock()
	return nil
}

func resetDedupe(t *testing.T) {
	t.Helper()
	dedupe = &dedupeSet{seen: map[string]*dedupeEntry{}}
	t.Cleanup(func() { detachedTimeout = 500 * time.Millisecond })
}

type countRec struct {
	mu    sync.Mutex
	codes []string
}

func (c *countRec) Count(_ context.Context, n string, _ float64, d ...obs.Dim) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n == FailedMetric && len(d) == 1 {
		c.codes = append(c.codes, d[0].Value)
	}
}
func (c *countRec) Timing(context.Context, string, time.Duration, ...obs.Dim) {}

func TestDetachedStoresOnceInItsOwnTransaction(t *testing.T) {
	resetDedupe(t)
	f, caller := &fakeDB{}, &rec{}
	ctx := ctxFor(ws1, deps())
	e := evt("issue.created", newID())
	e.Change = &ChangeSpec{EntityType: "Issue", Action: "create"}
	if err := EmitDetached(ctx, f, e); err != nil {
		t.Fatal(err)
	}
	if len(caller.Trace) != 0 || len(f.committed) != 1 {
		t.Fatalf("caller trace %v, committed txs %d", caller.Trace, len(f.committed))
	}
	r := f.committed[0]
	if len(r.of("outbox")) != 1 || len(r.of("change")) != 1 || strings.Join(r.Trace, ",") != "alloc,outbox,change" {
		t.Fatalf("trace %v", r.Trace)
	}
}

func TestDetachedAuditBeforeSyncID(t *testing.T) {
	resetDedupe(t)
	f := &fakeDB{}
	e := evt("role.published", newID())
	e.Audit = &AuditRow{Level: "security"}
	if err := EmitDetached(ctxFor(ws1, deps()), f, e); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.committed[0].Trace, ","); got != "audit,alloc,outbox" {
		t.Fatalf("lock order %s", got)
	}
}

func TestDetachedSameValidationAsEmit(t *testing.T) {
	resetDedupe(t)
	m, f := &countRec{}, &fakeDB{}
	d := deps()
	d.Metrics = m
	for _, e := range []Event{evt("no.such.type", newID()), evt("role.published", newID())} { // unknown type; AU type without Audit
		if err := EmitDetached(ctxFor(ws1, d), f, e); err == nil {
			t.Fatalf("%s accepted", e.Type)
		}
	}
	if len(f.committed) != 0 || strings.Join(m.codes, ",") != "unknown_type,invalid" {
		t.Fatalf("committed %d, codes %v", len(f.committed), m.codes)
	}
}

func TestDetachedTimeoutCancelsWorkAndLeaksNoGoroutine(t *testing.T) {
	resetDedupe(t)
	detachedTimeout = 40 * time.Millisecond
	m, f := &countRec{}, &fakeDB{block: true}
	d := deps()
	d.Metrics = m
	before := runtime.NumGoroutine()
	start := time.Now()
	err := EmitDetached(ctxFor(ws1, d), f, evt("issue.created", newID()))
	if !errors.Is(err, errTimeout) || time.Since(start) > 400*time.Millisecond {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
	for i := 0; i < 100 && runtime.NumGoroutine() > before; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before || strings.Join(m.codes, ",") != "timeout" {
		t.Fatalf("goroutines %d -> %d, codes %v", before, n, m.codes)
	}
}

func TestDetachedSurvivesCancelledCallerContext(t *testing.T) {
	resetDedupe(t)
	f := &fakeDB{}
	ctx, cancel := context.WithCancel(ctxFor(ws1, deps()))
	cancel()
	if err := EmitDetached(ctx, f, evt("issue.created", newID())); err != nil || len(f.committed) != 1 {
		t.Fatalf("err %v committed %d", err, len(f.committed))
	}
}
