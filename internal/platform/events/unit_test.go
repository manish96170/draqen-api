package events

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

type metricRec struct {
	r *rec
	d time.Duration
	n string
}

func (m *metricRec) Count(context.Context, string, float64, ...obs.Dim) {}
func (m *metricRec) Timing(_ context.Context, n string, d time.Duration, _ ...obs.Dim) {
	m.n, m.d = n, d
	m.r.log("metric")
}

type stepClock struct{ t time.Time }

func (c *stepClock) Now() time.Time { c.t = c.t.Add(7 * time.Millisecond); return c.t }

func deps() Deps { return Deps{Catalogue: cat} }

func TestOneTxManyEventsOneSyncIDOrderedSeq(t *testing.T) {
	r, id := &rec{}, newID()
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	for i, typ := range []string{"issue.created", "issue.updated", "comment.created"} {
		e := evt(typ, id)
		e.IdempotencyKey = IKVersion(id, i)
		if err := u.Emit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.Trace) != 0 {
		t.Fatalf("Emit wrote %v before Seal", r.Trace)
	}
	if err := u.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Trace, ","); got != "alloc,outbox,outbox,outbox" {
		t.Fatalf("trace %s", got)
	}
	for i, row := range r.of("outbox") {
		if row.Args[3] != int64(1) || row.Args[4] != i || row.Args[2] != ws1 {
			t.Fatalf("row %d: sync=%v seq=%v ws=%v", i, row.Args[3], row.Args[4], row.Args[2])
		}
	}
	if id, ok := u.SyncID(); !ok || id != 1 {
		t.Fatalf("SyncID %d %v", id, ok)
	}
	if again, _ := u.Seal(ctx); again != 1 || len(r.of("alloc")) != 1 {
		t.Fatal("Seal is not idempotent")
	}
}

func TestRollbackLeavesNothing(t *testing.T) {
	r, id := &rec{FailOn: "outbox"}, newID()
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	if err := u.Emit(ctx, evt("issue.created", id)); err != nil {
		t.Fatal(err)
	}
	err := u.Flush(ctx)
	if err == nil || strings.Contains(err.Error(), "secret-marker-xyz") {
		t.Fatalf("expected a failure without the foreign error text: %v", err)
	}
	if _, sealed := u.SyncID(); sealed {
		t.Fatal("a failed seal must not report sealed")
	}
	if err2 := u.Emit(ctx, evt("issue.updated", id)); err2 == nil {
		t.Fatal("a failed unit must refuse further emits (fail closed)")
	}
	if len(r.Rows) != 1 || r.Rows[0].Kind != "alloc" {
		t.Fatal("only the allocation reached the (doomed) transaction")
	}
}

func TestSealedRefusesEmitAndAuditOnly(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	_ = u.Emit(ctx, evt("issue.created", newID()))
	if _, err := u.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(u.Emit(ctx, evt("issue.updated", newID())), ErrSealed) || !errors.Is(u.AuditOnly(ctx, AuditRow{Action: "security.override_used"}), ErrSealed) {
		t.Fatal("expected ErrSealed")
	}
}

func TestNothingStagedNeverAllocates(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	if err := u.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Seal(ctx); !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("%v", err)
	}
	_ = u.AuditOnly(ctx, AuditRow{Action: "security.override_used", Level: "security", Outcome: "denied"})
	_ = u.Flush(ctx)
	if len(r.of("alloc")) != 0 || len(r.of("audit")) != 1 {
		t.Fatalf("trace %v", r.Trace)
	}
}

func TestNoIOBetweenAllocationAndCommit(t *testing.T) {
	r, id := &rec{}, newID()
	m := &metricRec{r: r}
	d := Deps{Catalogue: cat, Metrics: m, IssueSink: func(b *pgx.Batch, _ IssueInsert) { b.Queue("INSERT INTO issue_events VALUES (1)") }}
	ctx := clock.WithContext(ctxFor(ws1, d), &stepClock{t: at0})
	u := Begin(ctx, r, UnitOpts{})
	e := evt("issue.created", id)
	e.Issue = &IssueEventRow{IssueID: id, Kind: "created"}
	e.Change = &ChangeSpec{EntityType: "Issue", Action: "create"}
	_ = u.Emit(ctx, e)
	if _, err := u.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	after := false
	for _, s := range r.Trace {
		if s == "alloc" {
			after = true
			continue
		}
		if after && s != "metric" && s != "outbox" && s != "issue" && s != "change" {
			t.Fatalf("%q after the allocation: %v", s, r.Trace)
		}
	}
	if m.n != "SyncAllocMs" || m.d <= 0 {
		t.Fatalf("metric %q %v", m.n, m.d)
	}
}

func TestConcurrentEmitIsRaceFree(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = u.Emit(ctx, evt("issue.created", newID())) }()
	}
	wg.Wait()
	_, _ = u.Seal(ctx)
	if len(r.of("outbox")) != 20 || len(r.of("alloc")) != 1 {
		t.Fatalf("%d outbox rows", len(r.of("outbox")))
	}
}
