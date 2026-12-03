//go:build dbtest

package audit_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// The links between anchors are checked from the rows alone (no store): an anchor row removed from the middle, or a link edited, breaks the chain of
// anchors.
func TestAnchorLinksAreChecked(t *testing.T) {
	for name, sql := range map[string]string{
		"middle anchor removed": `DELETE FROM audit_anchors WHERE workspace_id = $1 AND seq_to = 4`,
		"link edited":           `UPDATE audit_anchors SET prev_anchor_hash = decode(repeat('ab', 32), 'hex') WHERE workspace_id = $1 AND seq_to = 6`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			ws, a := r.anchored(t, 2, 0)
			for range 2 {
				r.clk.Advance(time.Hour)
				r.seal(t, ws, 2)
				if _, err := a.AnchorWorkspace(context.Background(), ws); err != nil {
					t.Fatal(err)
				}
			}
			verifyOK(t, r.e, ws, audit.Verifier{CheckHead: true})
			r.e.attackAnchors(t, sql, ws)
			rep, err := (audit.Verifier{CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
			if err == nil || !rep.AnchorMismatch || !strings.Contains(rep.Reason, "does not follow the previous anchor") {
				t.Fatalf("%v %+v", err, rep)
			}
		})
	}
}

// The advisory lock serialises the planning of anchors per workspace (deterministic, like the head lock of the sealer).
func TestAnchorPlanningWaitsForTheWorkspaceLock(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 2)
	ctx := context.Background()
	tx, err := r.e.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit-anchor:' || $1::text, 0))`, ws.String()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	a := r.anchorer(t, r.store, 0)
	go func() { _, err := a.AnchorWorkspace(ctx, ws); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("the anchor was planned while the workspace lock was held: %v", err)
	case <-time.After(800 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The writer finishes a pending anchor before it makes another, so a written anchor after a pending one means a status was reset: a finding even
// when roots and objects all match.
func TestWrittenAnchorAfterPendingIsAFinding(t *testing.T) {
	r := newRig(t)
	ws, a := r.anchored(t, 2, 0)
	r.clk.Advance(time.Hour)
	r.seal(t, ws, 2)
	if _, err := a.AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	r.e.attackAnchors(t, `UPDATE audit_anchors SET status = 'pending' WHERE workspace_id = $1 AND seq_to = 2`, ws)
	rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if err == nil || !strings.Contains(rep.Reason, "follows a pending one") {
		t.Fatalf("%v %+v", err, rep)
	}
}
