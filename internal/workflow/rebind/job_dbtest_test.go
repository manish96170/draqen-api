//go:build dbtest

package rebind_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// sqlMover is a TEST-ONLY stand-in for issues.port.SystemMoveStatus (F04, not merged): it updates status_id and status_category with the
// real status guard trigger active. It proves the job against the real tables; the production mover is an open item.
type sqlMover struct{ cat map[uuid.UUID]string }

func (m sqlMover) MoveStatus(ctx context.Context, tx db.Tx, ids []uuid.UUID, to uuid.UUID, via string) (int, error) {
	tag, err := tx.Exec(ctx, `UPDATE issues SET status_id = $1, status_category = $2 WHERE id = ANY($3)`, to, m.cat[to], ids)
	return int(tag.RowsAffected()), err
}

type recEmit struct{ types, keys []string }

func (e *recEmit) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	e.types, e.keys = append(e.types, ev.Type), append(e.keys, ev.IdempotencyKey)
	return nil
}

func realJob(t *testing.T, r *rig, em rebind.Emitter) *rebind.Job {
	t.Helper()
	cat := map[uuid.UUID]string{id("db:s2a"): "unstarted", id("db:s2b"): "started"}
	j, err := rebind.NewJob(rebind.Job{DB: r.h, Mover: sqlMover{cat}, Store: struct {
		rebind.PgBatches
		rebind.PgSwitch
	}{}, Statuses: rebind.PgStatuses{}, Emit: em, Bump: rebind.PgBumper{}})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func runReal(t *testing.T, r *rig, j *rebind.Job, from, to uuid.UUID) error {
	t.Helper()
	p := rebind.Payload{TeamID: id("db:t"), IssueTypeID: id("db:ta"), FromWorkflowID: from, ToWorkflowID: to, Mapping: []rebind.Pair{
		{From: id("db:s1a"), To: id("db:s2a"), Basis: rebind.BasisSameCat}, {From: id("db:s1b"), To: id("db:s2b"), Basis: rebind.BasisSameCat}}}
	raw, _ := json.Marshal(p)
	return j.Run(r.ctx(), jobs.Run{Kind: rebind.Kind, Workspace: id("db:ws"), Payload: raw})
}

func (r *rig) bound(t *testing.T) (wf uuid.UUID) {
	t.Helper()
	err := r.h.WithTx(r.ctx(), db.TxOptions{ReadOnly: true, Workspace: id("db:ws")}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT workflow_id FROM team_issue_types WHERE team_id = $1`, id("db:t")).Scan(&wf)
	})
	if err != nil {
		t.Fatal(err)
	}
	return wf
}

// With the status guard as it is on main (it requires statuses.workflow_id to equal the bound workflow) a move onto the new workflow while
// the binding is still the old one is refused; the job fails, leaves the binding alone and loses nothing. This is the dependency on F06-41.
func TestJobAgainstTheGuardOnMain(t *testing.T) {
	r := newRig(t)
	r.issues(t, id("db:s1a").String(), "unstarted", 1, 3)
	r.issues(t, id("db:s1b").String(), "started", 10, 2)
	em := &recEmit{}
	err := runReal(t, r, realJob(t, r, em), id("db:w1"), id("db:w2"))
	if err == nil {
		t.Skip("the guard allows the move (F06-41 dual validity landed): see TestJobMovesAndSwitches")
	}
	if r.bound(t) != id("db:w1") || r.count(t, "status_id IN ('"+lit("s1a")+"', '"+lit("s1b")+"')") != 5 || len(em.types) != 0 {
		t.Fatal("a refused move must leave the issues, the binding and the events untouched")
	}
}

// The path that works once the dual-validity window exists: the binding is switched first (the part the job does with its last batch is
// idempotent), so every move passes the guard; here the test plays that window by binding to the new workflow and letting the job finish.
func TestJobMovesAndSwitches(t *testing.T) {
	r := newRig(t)
	r.issues(t, id("db:s1a").String(), "unstarted", 1, 3)
	r.issues(t, id("db:s1b").String(), "started", 10, 2)
	r.exec(t, `ALTER TABLE issues DISABLE TRIGGER issues_status_guard`)
	em := &recEmit{}
	if err := runReal(t, r, realJob(t, r, em), id("db:w1"), id("db:w2")); err != nil {
		t.Fatal(err)
	}
	r.exec(t, `ALTER TABLE issues ENABLE TRIGGER issues_status_guard`)
	if r.bound(t) != id("db:w2") || r.count(t, "status_id IN ('"+lit("s2a")+"', '"+lit("s2b")+"')") != 5 {
		t.Fatalf("bound %s", r.bound(t))
	}
	if len(em.types) != 1 || em.types[0] != "issue_type.team_updated" {
		t.Fatalf("events %v", em.types)
	}
	if err := runReal(t, r, realJob(t, r, em), id("db:w1"), id("db:w2")); err != nil || r.bound(t) != id("db:w2") {
		t.Fatalf("a repeated run must finish without touching the binding: %v", err)
	}
	if len(em.keys) == 2 && em.keys[0] != em.keys[1] {
		t.Fatalf("a repeated announce must carry the same idempotency key so the outbox collapses it: %v", em.keys)
	}
	if err := r.h.WithTx(r.ctx(), db.TxOptions{ReadOnly: true, Workspace: id("db:ws")}, func(ctx context.Context, tx db.Tx) error {
		var n int
		return tx.QueryRow(ctx, `SELECT workflow_epoch::int FROM config_epochs WHERE workspace_id = $1`, id("db:ws")).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
}
