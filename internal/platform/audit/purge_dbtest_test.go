//go:build dbtest

package audit_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// A chain with no row left is a retention purge only when the head is the last written anchor; a wipe of rows sealed after that anchor, a missing
// CheckHead, a moved head, and a pending anchor beyond the last written one are findings. The sealer then continues (TestPurgedPrefixNeedsItsAnchor).
func TestFullPurgeNeedsTheHeadAndTheLastAnchor(t *testing.T) {
	ctx := context.Background()
	v := func(r *rig, head bool) audit.Verifier { return audit.Verifier{Store: r.store, CheckHead: head} }
	t.Run("purge of anchored rows", func(t *testing.T) {
		r := newRig(t)
		ws, _ := r.anchored(t, 3, 0)
		r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1`, ws)
		if rep := verifyOK(t, r.e, ws, v(r, true)); rep.RowsChecked != 0 || !rep.HeadChecked {
			t.Fatalf("%+v", rep)
		}
		if rep, err := v(r, false).VerifyDB(ctx, r.e.openDB(t), ws); err == nil {
			t.Fatalf("without the head a purge cannot be told from a wipe: %+v", rep)
		}
	})
	t.Run("wipe of rows sealed after the anchor", func(t *testing.T) {
		r := newRig(t)
		ws, _ := r.anchored(t, 3, 0)
		r.seal(t, ws, 2)
		r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1`, ws)
		if rep, err := v(r, true).VerifyDB(ctx, r.e.openDB(t), ws); err == nil {
			t.Fatalf("accepted: %+v", rep)
		}
	})
	t.Run("head moved after the purge", func(t *testing.T) {
		r := newRig(t)
		ws, _ := r.anchored(t, 3, 0)
		r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1`, ws)
		if _, err := r.e.admin.Exec(ctx, `UPDATE audit_chain_heads SET last_seq = 2 WHERE workspace_id = $1`, ws); err != nil {
			t.Fatal(err)
		}
		if rep, err := v(r, true).VerifyDB(ctx, r.e.openDB(t), ws); err == nil {
			t.Fatalf("accepted: %+v", rep)
		}
	})
}
