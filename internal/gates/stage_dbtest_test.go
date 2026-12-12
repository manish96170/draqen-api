//go:build dbtest

package gates_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func countType(t *testing.T, r *rig, typ string) (n int) {
	t.Helper()
	r.tdb.OwnerExec(t, `GRANT SELECT ON outbox TO draqen_app`)
	r.read(t, r.ws, func(c context.Context, q db.Querier) error {
		return q.QueryRow(c, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = $2`, r.ws, typ).Scan(&n)
	})
	return n
}

func stageIn(t *testing.T, r *rig, out *gates.Outcome, ch *gates.Change) error {
	t.Helper()
	ch.Workspace, ch.Actor.WorkspaceID = r.ws, r.ws
	return r.h.WithTx(r.ctx(r.ws), db.TxOptions{Workspace: r.ws}, func(c context.Context, tx db.Tx) error { return out.Stage(c, tx, ch) })
}

// RULE-18: a system bypass stages gate.bypassed with its audit row and, with no grant, no gate.bypass_recorded.
func TestStageSystemBypass(t *testing.T) {
	r := newRig(t, "b")
	ch := change()
	ch.Actor.ActorType, ch.JobID = "system", id("job")
	out, err := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{}, gates.Deps{}).Evaluate(bg, nil, ch)
	if err != nil {
		t.Fatal(err)
	}
	if err = stageIn(t, r, out, ch); err != nil {
		t.Fatal(err)
	}
	if out.Pending() || countType(t, r, "gate.bypassed") != 1 || countType(t, r, "gate.bypass_recorded") != 0 {
		t.Fatal("expected one gate.bypassed and no bypass_recorded")
	}
}

// RULE-24: an importer bypass under a grant stages gate.bypassed once and gate.bypass_recorded per gate.
func TestStageImporterBypassRecordsEachGate(t *testing.T) {
	r := newRig(t, "g")
	ch := change()
	ch.Via, ch.BypassGates, ch.JobID, ch.Chunk = "import", true, id("job"), 3
	l := fakeLoader{exact: edge(gate("a", "comment_required", commentCfg, 0), gate("b", "comment_required", commentCfg, 1))}
	out, err := evaluator(l, fakePolicy{bypass: true}, gates.Deps{}).Evaluate(bg, nil, ch)
	if err != nil {
		t.Fatal(err)
	}
	if err = stageIn(t, r, out, ch); err != nil {
		t.Fatal(err)
	}
	if countType(t, r, "gate.bypassed") != 1 || countType(t, r, "gate.bypass_recorded") != 2 {
		t.Fatal("expected 1 gate.bypassed and 2 gate.bypass_recorded")
	}
}

func TestStageOverride(t *testing.T) {
	r := newRig(t, "o")
	ch := change()
	ch.Override = &gates.Override{Reason: "customer asked"}
	out, err := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{override: true}, gates.Deps{}).Evaluate(bg, nil, ch)
	if err != nil {
		t.Fatal(err)
	}
	if err = stageIn(t, r, out, ch); err != nil {
		t.Fatal(err)
	}
	if countType(t, r, "gate.overridden") != 1 || out.Err("ui") != nil {
		t.Fatal("expected one gate.overridden and a clean Err")
	}
}
