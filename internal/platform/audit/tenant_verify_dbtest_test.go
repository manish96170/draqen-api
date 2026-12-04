//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// audit.verify (a tenant action) runs as draqen_app under its own workspace context: the chain and the anchors of the context workspace verify,
// the chain of another workspace shows no row and fails closed (its anchor objects exist in the store but no anchor row is visible), and a
// tampered row is found. The caller passes the context workspace; the endpoint is F22.
func TestTenantVerifiesItsOwnChainWithTheAppRole(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 4, 0)
	other, _ := r.anchored(t, 3, 0)
	ctx := context.Background()
	verify := func(as, target uuid.UUID) (audit.Report, error) {
		tx, err := r.e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, as, uuid.New()); err != nil {
			t.Fatal(err)
		}
		return audit.Verifier{Store: r.store}.Verify(ctx, tx, target)
	}
	if rep, err := verify(ws, ws); err != nil || rep.RowsChecked != 4 || rep.AnchorsChecked != 1 || rep.HeadChecked {
		t.Fatalf("%v %+v", err, rep)
	}
	if rep, err := verify(ws, other); !errors.Is(err, audit.ErrChainBroken) || rep.RowsChecked != 0 || rep.AnchorsChecked != 0 || rep.LastSeq != 0 {
		t.Fatalf("a foreign workspace must show no row and fail closed: %v %+v", err, rep)
	}
	r.e.attack(t, `UPDATE audit_log SET action = 'x' WHERE workspace_id = $1 AND workspace_seq = 2`, ws)
	if rep, err := verify(ws, ws); err == nil || rep.FirstBadSeq != 2 {
		t.Fatalf("%v %+v", err, rep)
	}
}
