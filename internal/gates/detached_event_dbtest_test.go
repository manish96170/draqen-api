//go:build dbtest

package gates_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// RULE-25 on a real database: the issue transaction rolls back, the detached gate.failed stays once, and a retry inside 10 s adds nothing.
func TestRule25DetachedFailedEventSurvivesRollbackOnce(t *testing.T) {
	r := newRig(t, "f")
	ctx := clock.WithContext(r.ctx(r.ws), clock.Fake(time.Date(2026, 12, 12, 10, 0, 3, 0, time.UTC)))
	ch := change()
	ch.Workspace, ch.TeamID = r.ws, id("fteam")
	ch.Actor.WorkspaceID = r.ws
	out := &gates.Outcome{Failures: []gates.GateFailure{{GateID: id("fg"), GateType: "comment_required", Message: "m", Missing: []gates.Missing{{Field: "comment", Reason: "comment_missing"}}}}}
	var err error
	_ = r.h.WithTx(ctx, db.TxOptions{}, func(c context.Context, _ db.Tx) error {
		err = gates.EmitFailedDetached(c, r.h, ch, out)
		return errBoom
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = gates.EmitFailedDetached(ctx, r.h, ch, out); err != nil {
		t.Fatal(err)
	}
	r.tdb.OwnerExec(t, `GRANT SELECT ON outbox TO draqen_app`)
	var n int
	r.read(t, r.ws, func(c context.Context, q db.Querier) error {
		return q.QueryRow(c, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'gate.failed'`, r.ws).Scan(&n)
	})
	if n != 1 {
		t.Fatalf("%d gate.failed rows, want 1", n)
	}
}

var errBoom = errors.New("business rule")
