//go:build dbtest

package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// RESIDUAL, pinned on purpose (review M04): rows sealed after the last anchor are protected only by the database. An attacker who rewrites them and
// the head is not seen, and **the next anchor does not reveal it either**: it commits the forged suffix. The pre-anchor state of those rows is
// evidence nobody captured. The report says how many rows had no anchor behind them (UnanchoredRows) so a caller can see the exposure; closing it
// needs evidence taken before the rewrite (an owner decision, proposal in the PR).
func TestResidualRewriteBeforeAnAnchorIsNeverDetected(t *testing.T) {
	r := newRig(t)
	ws, a := r.anchored(t, 4, 0)
	r.seal(t, ws, 3)
	rep := verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
	if rep.UnanchoredRows != 3 {
		t.Fatalf("exposure not reported: %+v", rep)
	}
	r.rewrite(t, ws, 5)
	verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
	r.clk.Advance(time.Hour)
	if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
		t.Fatalf("next anchor: %v %v", wrote, err)
	}
	if rep := verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true}); rep.AnchorsChecked != 2 || rep.UnanchoredRows != 0 {
		t.Fatalf("the forged suffix is now anchored and verifies: %+v", rep)
	}
}
