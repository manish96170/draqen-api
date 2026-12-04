//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// A pending anchor whose object is not visible is incomplete, not fine (it is what a delete marker over a locked version looks like); with the
// object in place it verifies as evidence. The report says so and Verify returns ErrIncomplete.
func TestPendingAnchorWithoutObjectIsIncomplete(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 3)
	cs := &crashStore{Store: r.store, before: true}
	if _, err := r.anchorer(t, cs, 0).AnchorWorkspace(context.Background(), ws); !errors.Is(err, errCrash) {
		t.Fatal(err)
	}
	rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if !errors.Is(err, audit.ErrIncomplete) || rep.OK() || rep.PendingAnchors != 1 || rep.Reason != "" {
		t.Fatalf("%v %+v", err, rep)
	}
	if _, err := r.anchorer(t, r.store, 0).AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
}

// UnanchoredRows in every state: nothing sealed, sealed but no anchor, pending only, anchored, anchored plus later rows, fully purged.
func TestUnanchoredRowsInEveryState(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	v := audit.Verifier{Store: r.store, CheckHead: true}
	unanchored := func(ws uuid.UUID) int64 {
		rep, err := v.VerifyDB(ctx, r.e.openDB(t), ws)
		if err != nil && !errors.Is(err, audit.ErrIncomplete) {
			t.Fatalf("%v %+v", err, rep)
		}
		return rep.UnanchoredRows
	}
	if n := unanchored(uuid.New()); n != 0 {
		t.Errorf("empty: %d", n)
	}
	ws := uuid.New()
	r.seal(t, ws, 3)
	if n := unanchored(ws); n != 3 {
		t.Errorf("no anchor: %d", n)
	}
	cs := &crashStore{Store: r.store, before: true}
	_, _ = r.anchorer(t, cs, 0).AnchorWorkspace(ctx, ws)
	if n := unanchored(ws); n != 3 {
		t.Errorf("pending only: %d", n)
	}
	if _, err := r.anchorer(t, r.store, 0).AnchorWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	if n := unanchored(ws); n != 0 {
		t.Errorf("anchored: %d", n)
	}
	r.seal(t, ws, 2)
	if n := unanchored(ws); n != 2 {
		t.Errorf("anchored plus later rows: %d", n)
	}
	w2, _ := r.anchored(t, 2, 0)
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1`, w2)
	if n := unanchored(w2); n != 0 {
		t.Errorf("purged: %d", n)
	}
}
