//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// sqlMover stands in for the issues module on the real database: it writes issues.cycle_id on the transaction it is given, as BatchSetCycle will.
type sqlMover struct {
	fail  bool
	calls int
	mu    sync.Mutex
}

func (m *sqlMover) BatchSetCycle(ctx context.Context, tx db.Tx, ws uuid.UUID, ids []uuid.UUID, from uuid.UUID, to *uuid.UUID, _ string, _ uuid.UUID) (cycles.MoveResult, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	tag, err := tx.Exec(ctx, `UPDATE issues SET cycle_id = $4 WHERE workspace_id = $1 AND id = ANY($2) AND cycle_id = $3`, ws, ids, from, to)
	if err != nil {
		return cycles.MoveResult{}, err
	}
	if m.fail {
		return cycles.MoveResult{}, errMover
	}
	return cycles.MoveResult{Moved: int(tag.RowsAffected())}, nil
}

// bulk inserts n unfinished issues into the cycle in one statement (plus the finished ones asked for).
func (r *rig) bulk(t *testing.T, cycle uuid.UUID, n, done int) {
	t.Helper()
	issueSeq += n + done
	base := issueSeq - n - done
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, cycle_id, estimate_points)
SELECT gen_random_uuid(), '%s', '%s', %d + g, '%s', 'Issue ' || g, CASE WHEN g <= %d THEN '%s'::uuid ELSE '%s'::uuid END,
  CASE WHEN g <= %d THEN 'started' ELSE 'completed' END, 'k' || lpad((%d + g)::text, 8, '0'), '%s', 1
FROM generate_series(1, %d) g`, r.ws, r.ws, r.team, base, id(r.tag+"it"), n, id(r.tag+"s2"), id(r.tag+"s3"), n, base, cycle, n+done))
}

func (r *rig) completeSvc(t *testing.T, mv cycles.IssueMover) (*cycles.Cycles, *rec) {
	t.Helper()
	ev := &rec{}
	svc, err := cycles.New(r.h, r.store, ev, &testkit.Authorizer{}, allVisible{r.ws}, &policy{})
	if err != nil {
		t.Fatal(err)
	}
	svc.WithCompletions(cycles.PgCompletions{Ring: r.store.Ring}).WithMover(mv, &fakeEnq{})
	return svc, ev
}

func (r *rig) openCount(t *testing.T, cycle uuid.UUID) (n int) {
	t.Helper()
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM issues WHERE workspace_id = $1 AND cycle_id = $2`, r.ws, cycle).Scan(&n)
	})
	return n
}

func (r *rig) completeOnce(ctx context.Context, svc *cycles.Cycles, cycle uuid.UUID, in cycles.CompleteInput) (cycles.CompleteResult, error) {
	var res cycles.CompleteResult
	err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) (err error) {
		res, err = svc.Complete(ctx, tx, cycle, in)
		return err
	})
	return res, err
}

// Acceptance of F11-03: the double click. Many concurrent completions of one cycle on the real database: exactly one wins, every other answers the
// state conflict (ErrCompleted, 409), and the unfinished issues are moved once.
func TestRULE_9_DoubleClickRaceExactlyOneWinsOnTheDatabase(t *testing.T) {
	r := newRig(t, "m")
	r.seedIssues(t)
	mv := &sqlMover{}
	svc, ev := r.completeSvc(t, mv)
	ctx := r.actorCtx()
	cur := r.insert(t, r.team, 1, 25, 14, 0) // started 5 days before now
	nxt := r.insert(t, r.team, 2, 39, 14, 0)
	r.bulk(t, cur.ID, 20, 3)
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
	wins, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, cycles.ErrCompleted):
			conflicts++
		default:
			t.Fatalf("unexpected: %v", err)
		}
	}
	if wins != 1 || conflicts != len(errs)-1 {
		t.Fatalf("%d wins, %d conflicts", wins, conflicts)
	}
	if mv.calls != 1 || r.openCount(t, nxt.ID) != 20 || r.openCount(t, cur.ID) != 3 {
		t.Fatalf("mover calls %d, target holds %d, source holds %d", mv.calls, r.openCount(t, nxt.ID), r.openCount(t, cur.ID))
	}
	done := 0
	for _, ty := range ev.types() {
		if ty == "cycle.completed" {
			done++
		}
	}
	if done != 1 {
		t.Fatalf("cycle.completed staged %d times", done)
	}
}

// A mover that fails after it wrote leaves no trace: the issues, the completion row and the state are those of before (one transaction).
func TestRULE_9_MoverFailureRollsBackTheWholeCompletion(t *testing.T) {
	r := newRig(t, "n")
	r.seedIssues(t)
	svc, _ := r.completeSvc(t, &sqlMover{fail: true})
	ctx := r.actorCtx()
	cur := r.insert(t, r.team, 1, 25, 14, 0)
	nxt := r.insert(t, r.team, 2, 39, 14, 0)
	r.bulk(t, cur.ID, 5, 0)
	if _, err := r.completeOnce(ctx, svc, cur.ID, cycles.CompleteInput{DefaultAction: cycles.ActionRollover, TargetCycleID: &nxt.ID}); !errors.Is(err, errMover) {
		t.Fatalf("%v", err)
	}
	var rows int
	var completed *time.Time
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM cycle_completions WHERE workspace_id = $1`, r.ws).Scan(&rows); err != nil {
			return err
		}
		return q.QueryRow(ctx, `SELECT completed_at FROM cycles WHERE workspace_id = $1 AND id = $2`, r.ws, cur.ID).Scan(&completed)
	})
	if rows != 0 || completed != nil || r.openCount(t, cur.ID) != 5 || r.openCount(t, nxt.ID) != 0 {
		t.Fatalf("rows=%d completed=%v source=%d target=%d", rows, completed, r.openCount(t, cur.ID), r.openCount(t, nxt.ID))
	}
	if _, err := r.completeOnce(ctx, svc, cur.ID, cycles.CompleteInput{DefaultAction: cycles.ActionKeep}); err != nil {
		t.Fatalf("the cycle must still be completable: %v", err)
	}
}
