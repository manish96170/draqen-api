//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// A cycle far above the old 20,000 cap: 8 concurrent completes plan exactly one header and one job, nothing moves, and the row lock plus the pending
// check under it are the only serialisation (no unique index backs the active plan).
func TestRULE_11_HugeCycleRaceYieldsOnePlanAndOneJob(t *testing.T) {
	r := newRig(t, "u")
	r.seedIssues(t)
	mv, enq := &sqlMover{}, &syncEnq{}
	svc, _ := r.completeSvc(t, mv)
	svc.WithMover(mv, enq)
	ctx := r.actorCtx()
	cur := r.insert(t, r.team, 1, 25, 14, 0)
	nxt := r.insert(t, r.team, 2, 39, 14, 0)
	r.bulk(t, cur.ID, 25000, 10)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.completeOnce(ctx, svc, cur.ID, cycles.CompleteInput{DefaultAction: cycles.ActionRollover, TargetCycleID: &nxt.ID})
		}()
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, cycles.ErrCompleted):
			t.Fatalf("unexpected: %v", err)
		}
	}
	var rows int
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM cycle_completions WHERE workspace_id = $1 AND cycle_id = $2`, r.ws, cur.ID).Scan(&rows)
	})
	if wins != 1 || enq.n != 1 || rows != 1 || mv.calls != 0 || r.openCount(t, cur.ID) != 25010 {
		t.Fatalf("wins=%d jobs=%d rows=%d calls=%d source=%d", wins, enq.n, rows, mv.calls, r.openCount(t, cur.ID))
	}
}

type syncEnq struct {
	mu sync.Mutex
	n  int
}

func (e *syncEnq) Enqueue(context.Context, db.Tx, uuid.UUID, cycles.RolloverJob) (uuid.UUID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.n++
	return uuid.New(), nil
}

func TestUnfinishedOfRefusesAnOversizedIdList(t *testing.T) {
	r := newRig(t, "v")
	ids := make([]uuid.UUID, cycles.MaxOverrides+1)
	for i := range ids {
		ids[i] = uuid.New()
	}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		var fe *cycles.FieldError
		if _, err := (cycles.PgCompletions{}).UnfinishedOf(ctx, q, r.ws, uuid.New(), ids); !errors.As(err, &fe) {
			t.Fatalf("oversized: %v", err)
		}
		if _, err := (cycles.PgCompletions{}).UnfinishedOf(ctx, q, r.ws, uuid.New(), ids[:cycles.MaxOverrides]); err != nil {
			t.Fatalf("at the cap: %v", err)
		}
		return nil
	})
}
