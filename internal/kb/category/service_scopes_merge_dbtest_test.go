//go:build dbtest

package category_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// mergeAway marks customer c1 as merged into c2 (the state customer.merged leaves in customers) and returns (source, target).
func (r *rig) mergeAway(t *testing.T, ws uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	r.owner(t, ws, `UPDATE customers SET merged_into_customer_id = '`+sid(ws, "c2").String()+`' WHERE id = '`+sid(ws, "c1").String()+`'`)
	return sid(ws, "c1"), sid(ws, "c2")
}

func (r *rig) rewrite(t *testing.T, ws, src, tgt uuid.UUID) (res scopes.MergeResult) {
	t.Helper()
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (e error) {
		res, e = scopes.RewriteCustomer(ctx, tx, ws, src, tgt)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A customer merged into another keeps the access it had: until the rewrite the category scoped to the source hides from the target.
func TestMergeRewriteGivesTheTargetCustomerTheAccessOfTheSource(t *testing.T) {
	ws := wsID("sc-merge-reader")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	p := r.scopedCat(t, ws, "Parent cat", nil)
	kid := r.scopedCat(t, ws, "Kid cat", &p.ID)
	p = r.mustScopes(t, ws, p, cust(ws, "1"), cust(ws, "3")).Category
	src, tgt := r.mergeAway(t, ws)
	if r.listed(t, ws, "2", p.ID) || r.listed(t, ws, "2", kid.ID) {
		t.Fatal("before the rewrite the target customer does not read the category of the source")
	}
	if res := r.rewrite(t, ws, src, tgt); res.Moved != 1 || res.Dropped != 0 {
		t.Fatalf("%+v", res)
	}
	if !r.listed(t, ws, "2", p.ID) || !r.listed(t, ws, "2", kid.ID) || !r.listed(t, ws, "3", p.ID) || r.listed(t, ws, "1", p.ID) {
		t.Fatal("the target customer reads what the source read; the others are as before")
	}
	if got := r.mustScopes(t, ws, p, cust(ws, "2"), cust(ws, "3")); got.Version != p.Version || len(got.Scopes) != 2 {
		t.Fatalf("the rewritten list is the stored list: no bump for the same list (%d, %+v)", got.Version, got.Scopes)
	}
}

func TestMergeRewriteWithTheTargetAlreadyScopedKeepsOneRowAndTouchesNoVersionOrEvent(t *testing.T) {
	ws := wsID("sc-merge-conflict")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.mustScopes(t, ws, r.scopedCat(t, ws, "Cat both", nil), cust(ws, "1"), cust(ws, "2")).Category
	src, tgt := r.mergeAway(t, ws)
	ev := r.events(t, ws, "kb_category.updated")
	if res := r.rewrite(t, ws, src, tgt); res.Dropped != 1 || res.Moved != 0 {
		t.Fatalf("%+v", res)
	}
	if res := r.rewrite(t, ws, src, tgt); res != (scopes.MergeResult{}) {
		t.Fatalf("twice: %+v", res)
	}
	if r.rows(t, ws, c.ID) != 1 || r.version(t, ws, c.ID) != c.Version || r.events(t, ws, "kb_category.updated") != ev {
		t.Fatal("one row, same version, no event")
	}
}

// A merge in flight (its scope rows locked, not committed) and a SetScopes that names the target customer: the writer waits on the unique key,
// hits it after the commit and runs again, and ends with the list it asked for.
func TestSetScopesWaitsForAMergeInFlightAndEndsWithItsList(t *testing.T) {
	l := newLockRig(t, "sc-merge-race")
	r, ws := l.r, l.ws
	r.seedScopes(t, ws)
	c := r.mustScopes(t, ws, r.scopedCat(t, ws, "Cat A", nil), cust(ws, "1")).Category
	src, tgt := r.mergeAway(t, ws)
	moved, release := make(chan struct{}), make(chan struct{})
	merged := make(chan error, 1)
	go func() {
		merged <- r.h.WithTx(r.ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
			if _, err := scopes.RewriteCustomer(ctx, tx, ws, src, tgt); err != nil {
				return err
			}
			close(moved)
			<-release
			return nil
		})
	}()
	<-moved
	done := make(chan error, 1)
	go func() { done <- r.put(ws, c.ID, 0, cust(ws, "2"), cust(ws, "3"))() }()
	l.waitWaiters(t, 1)
	select {
	case err := <-done:
		t.Fatalf("the writer did not wait for the merge: %v", err)
	default:
	}
	close(release)
	if err := <-merged; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("set scopes: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("set scopes did not finish")
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_id IN ($2, $3)`, c.ID, tgt, sid(ws, "c3")); n != 2 || r.rows(t, ws, c.ID) != 2 {
		t.Fatalf("rows %d", r.rows(t, ws, c.ID))
	}
}

func TestMergeRewriteIsPerWorkspaceAndLeavesTiersAndTheOtherKindOfTargetAlone(t *testing.T) {
	wa, wb := wsID("sc-merge-a"), wsID("sc-merge-b")
	r := newRig(t, wa, wb)
	r.seedScopes(t, wa)
	r.seedScopes(t, wb)
	a := r.mustScopes(t, wa, r.scopedCat(t, wa, "Cat A", nil), cust(wa, "1"), tier(wa, "1")).Category
	b := r.mustScopes(t, wb, r.scopedCat(t, wb, "Cat B", nil), cust(wb, "1")).Category
	src, tgt := r.mergeAway(t, wa)
	r.rewrite(t, wa, src, tgt)
	if r.count(t, wa, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_type = 'tier'`, a.ID) != 1 ||
		r.count(t, wb, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_id = $2`, b.ID, cust(wb, "1").ID) != 1 {
		t.Fatal("tier scopes and another workspace are untouched")
	}
}
