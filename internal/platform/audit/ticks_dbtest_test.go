//go:build dbtest

package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// The ticks run through the real scheduler on the real roles: a slot seals the unsealed rows and writes the anchor, a replayed slot does nothing
// more, the nightly catch-up is a second tick, and the registry has an enabled hourly and a nightly job kind.
func TestTicksRunThroughTheScheduler(t *testing.T) {
	r := newRig(t)
	e := start(t) // its own database: a failing workspace of another test would fail the tick, as it should
	t.Cleanup(func() { _ = e.cleanup() })
	r.e = e
	ctx := context.Background()
	d := e.openDB(t)
	s, err := audit.NewSealer(d, audit.Config{BatchSize: 2, Clock: clock.System()})
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := audit.Ticks(s, r.anchorer(t, r.store, 0))
	if err != nil || len(ticks) != 2 || ticks[0].Cadence != time.Hour || ticks[1].Cadence != 24*time.Hour {
		t.Fatalf("%+v %v", ticks, err)
	}
	if _, err := audit.Ticks(nil, nil); err == nil {
		t.Fatal("nil sealer accepted")
	}
	sc, err := scheduler.New(d, ticks...)
	if err != nil {
		t.Fatal(err)
	}
	ws := uuid.New()
	e.seed(t, ws, 5, 1)
	if err := sc.Handle(ctx, audit.TickSeal, time.Now()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, ws); n != 5 {
		t.Fatalf("%d of 5 rows sealed by the hourly tick", n)
	}
	if st := r.anchorStatus(t, ws); st != "written" {
		t.Fatalf("anchor %q", st)
	}
	ws2 := uuid.New()
	e.seed(t, ws2, 1, 1)
	if err := sc.Handle(ctx, audit.TickSeal, time.Now()); err != nil || e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, ws2) != 0 {
		t.Fatalf("a replayed slot must not run again: %v", err)
	}
	if err := sc.Handle(ctx, audit.TickCatchup, time.Now()); err != nil || e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, ws2) != 1 {
		t.Fatalf("the nightly catch-up must seal what is left: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM job_kinds WHERE (key, cadence) IN (('system.audit_seal', 'hourly'), ('system.audit_seal_catchup', 'nightly')) AND enabled`); n != 2 {
		t.Fatalf("%d of 2 job kinds", n)
	}
}
