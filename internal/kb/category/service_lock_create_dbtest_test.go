//go:build dbtest

package category_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

// A create under a parent locks the parent's whole chain root to leaf (the same statement as the writers that move or rename), so a
// publisher that holds FOR SHARE on an ANCESTOR (not only the parent) blocks it until released.
func TestCreateWaitsForAnAncestorShareLock(t *testing.T) {
	l := newLockRig(t, "lock-create")
	r, ws := l.r, l.ws
	top := r.create(t, ws, "Top", nil)
	mid := r.create(t, ws, "Mid", &top.ID)
	l.exec(t, l.owner, `BEGIN`)
	l.share(t, top.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Leaf", ParentID: &mid.ID})
		done <- err
	}()
	l.waitOnRow(t, top.ID)
	select {
	case err := <-done:
		t.Fatalf("the create did not wait for the ancestor share lock: %v", err)
	default:
	}
	l.exec(t, l.owner, `COMMIT`)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("create: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the create did not finish")
	}
}
