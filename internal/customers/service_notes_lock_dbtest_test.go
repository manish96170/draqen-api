//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
)

// Two creators race for the last pinned slot: a test connection holds the customer row, both are seen waiting in pg_locks (bounded poll), the lock is
// released and exactly one of them wins the fifth pin.
func TestRacingPinnersNeverExceedFive(t *testing.T) {
	l := newLockRigWith(t, newRig(t, "nrace", notePpl))
	r := l.r
	c := r.create(t, "all", customers.CreateInput{Name: "Acme"})
	for i := 0; i < 4; i++ {
		r.note(t, "all", c.Slug(), "p", true)
	}
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, tag := range []string{"all", "all2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.svc.CreateNote(deadline(t, r), r.actor(tag), customers.NoteCreate{Ref: c.Slug(), Body: doc("race"), Pinned: true})
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	ok, full := 0, 0
	for _, e := range errs {
		switch {
		case e == nil:
			ok++
		case code(e) == customers.CodePinnedLimit:
			full++
		default:
			t.Errorf("unexpected %v", e)
		}
	}
	if ok != 1 || full != 1 {
		t.Fatalf("ok=%d full=%d", ok, full)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customer_notes WHERE is_pinned AND deleted_at IS NULL`); n != 5 {
		t.Fatalf("%d pinned", n)
	}
}

// Cancelled during the lock wait: no note, no event.
func TestNoteWriteCancelledDuringTheLockWaitLeavesNothing(t *testing.T) {
	l := newLockRigWith(t, newRig(t, "ncancel", notePpl))
	r := l.r
	c := r.create(t, "all", customers.CreateInput{Name: "Acme"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err = r.svc.CreateNote(ctx, r.actor("all"), customers.NoteCreate{Ref: c.Slug(), Body: doc("x")})
	}()
	l.waiters(t, 1)
	cancel()
	wg.Wait()
	l.exec(t, `ROLLBACK`)
	if !errors.Is(err, context.Canceled) || isApp(err) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if n := r.ownerInt(t, `SELECT (SELECT count(*) FROM customer_notes) + (SELECT count(*) FROM outbox WHERE type LIKE 'customer.note%')`); n != 0 {
		t.Fatalf("%d rows left", n)
	}
	pre, cancel2 := context.WithCancel(r.ctx)
	cancel2()
	if err = r.svc.DeleteNote(pre, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: c.ID()}); !errors.Is(err, context.Canceled) || isApp(err) {
		t.Errorf("pre-cancelled: %v", err)
	}
}
