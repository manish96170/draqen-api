//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// RULE-11 on the database: above 200 nothing moves in the request, only the completion header is stored (no plan items) and one job is queued.
func TestRULE_11_Over200StoresThePlanAndMovesNothingOnTheDatabase(t *testing.T) {
	r := newRig(t, "o")
	r.seedIssues(t)
	mv, enq := &sqlMover{}, &fakeEnq{}
	svc, _ := r.completeSvc(t, mv)
	svc.WithMover(mv, enq)
	ctx := r.actorCtx()
	cur := r.insert(t, r.team, 1, 25, 14, 0)
	nxt := r.insert(t, r.team, 2, 39, 14, 0)
	r.bulk(t, cur.ID, 201, 2)
	res, err := r.completeOnce(ctx, svc, cur.ID, cycles.CompleteInput{DefaultAction: cycles.ActionRollover, TargetCycleID: &nxt.ID})
	if err != nil || res.Job == nil || len(enq.jobs) != 1 || mv.calls != 0 {
		t.Fatalf("%v %+v jobs=%d calls=%d", err, res, len(enq.jobs), mv.calls)
	}
	var items, empty int
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM cycle_completion_items WHERE workspace_id = $1 AND completion_id = $2 AND action = 'rollover' AND to_cycle_id = $3`,
			r.ws, enq.jobs[0].CompletionID, nxt.ID).Scan(&items); err != nil {
			return err
		}
		return q.QueryRow(ctx, `SELECT count(*) FROM cycle_completions WHERE workspace_id = $1 AND cycle_id = $2 AND NOT (summary ? 'v')`, r.ws, cur.ID).Scan(&empty)
	})
	if items != 0 || empty != 1 || r.openCount(t, cur.ID) != 203 {
		t.Fatalf("items=%d running=%d source=%d", items, empty, r.openCount(t, cur.ID))
	}
	if _, err := r.completeOnce(ctx, svc, cur.ID, cycles.CompleteInput{DefaultAction: cycles.ActionRollover}); !errors.Is(err, cycles.ErrCompleted) {
		t.Fatalf("a second click while the job runs: %v", err)
	}
}

// The preview on the real database: unfinished issues only, the viewer predicate, the cursor over the ring, the workspace cap and tenant isolation.
func TestPreviewOnTheDatabase(t *testing.T) {
	r := newRig(t, "p")
	r.seedIssues(t)
	svc, _ := r.completeSvc(t, &sqlMover{})
	svc.WithPageCap(capN(10))
	ctx := r.actorCtx()
	cur := r.insert(t, r.team, 1, 25, 14, 0)
	r.bulk(t, cur.ID, 25, 4)
	r.insert(t, r.team, 2, 39, 14, 0)
	var all []string
	after := ""
	for page := 0; ; page++ {
		var p cycles.Preview
		err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) (err error) {
			p, err = svc.CompletePreview(ctx, tx, cur.ID, 0, after)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Issues) > 10 || p.Total != 25 || p.Target == nil || p.Target.Number != 2 {
			t.Fatalf("page %d: n=%d total=%d target=%+v", page, len(p.Issues), p.Total, p.Target)
		}
		for _, i := range p.Issues {
			if i.StatusCategory != "started" || i.Identifier == "" {
				t.Fatalf("issue %+v", i)
			}
			all = append(all, i.ID.String())
		}
		if !p.HasNext {
			break
		}
		after = p.EndCursor
	}
	sort.Strings(all)
	for i := 1; i < len(all); i++ {
		if all[i] == all[i-1] {
			t.Fatal("an issue on two pages")
		}
	}
	if len(all) != 25 {
		t.Fatalf("saw %d of 25", len(all))
	}
	err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		if _, err := svc.CompletePreview(ctx, tx, cur.ID, 11, ""); !errors.Is(err, cycles.ErrPageTooLarge) {
			t.Fatalf("above the cap: %v", err)
		}
		if _, err := svc.CompletePreview(ctx, tx, cur.ID, 5, "tampered"); !errors.Is(err, cycles.ErrBadCursor) {
			t.Fatalf("tampered cursor: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r.otherWorkspaceCannotPreview(t, svc, cur.ID)
}

// another workspace cannot read the preview of a cycle it does not own.
func (r *rig) otherWorkspaceCannotPreview(t *testing.T, svc *cycles.Cycles, cycle uuid.UUID) {
	t.Helper()
	other := reqctx.WithActor(r.ctx, reqctx.Actor{WorkspaceID: id("other-ws"), MemberType: "internal", ActorType: "system"})
	err := r.h.WithTx(other, db.TxOptions{Workspace: id("other-ws"), ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		_, err := svc.CompletePreview(ctx, tx, cycle, 0, "")
		return err
	})
	if err == nil {
		t.Fatal("another workspace read the preview")
	}
}
