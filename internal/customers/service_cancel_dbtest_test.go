//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func ctxErr(err error) bool {
	var ae *apperr.Error
	return (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && (!errors.As(err, &ae) || ae.Code != apperr.CodeConflict)
}

// R4-3: real cancellation and deadlines reach the caller as context errors (never a 409 or 422) and nothing is written.
func TestCancellationAndDeadlinesAreContextErrors(t *testing.T) {
	r := newRig(t, "cancel2", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	patch := func(ctx context.Context) error {
		_, err := r.svc.Update(ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(7), Name: ptr("Changed")})
		return err
	}
	cancelled, cancel := context.WithCancel(r.ctx)
	cancel()
	expired, cancel2 := context.WithDeadline(r.ctx, time.Now().Add(-time.Second))
	defer cancel2()
	for name, ctx := range map[string]context.Context{"cancelled before": cancelled, "expired deadline": expired} {
		if err := patch(ctx); !ctxErr(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE name = 'Changed' OR version <> 1`); n != 0 {
		t.Fatalf("%d rows written", n)
	}
}

// Cancelled DURING the lock wait: a second connection holds the row; the PATCH is seen waiting in pg_locks, then its context is cancelled.
func TestCancellationDuringTheLockWait(t *testing.T) {
	l := newLockRig(t, "cancelwait")
	r := l.r
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err = r.svc.Update(ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Changed")})
	}()
	l.waiters(t, 1)
	cancel()
	wg.Wait()
	l.exec(t, `ROLLBACK`)
	if !ctxErr(err) {
		t.Fatalf("want a context error, got %v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE name = 'Changed'`); n != 0 {
		t.Fatalf("%d rows written", n)
	}
}
