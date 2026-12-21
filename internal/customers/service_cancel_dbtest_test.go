//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// isApp reports an application problem (409, 422, 403, 404 ...) anywhere in the chain, including one that WRAPS a context error.
func isApp(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae)
}

// snap counts audit_log, audit_payloads and outbox rows of the workspace and reads the customer row (version, updated_at, name).
func (r *rig) snap(t *testing.T, id uuid.UUID) string {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	var s string
	err := cn.QueryRow(bg, `SELECT (SELECT count(*) FROM audit_log WHERE workspace_id = $1)::text || '/' || (SELECT count(*) FROM audit_payloads WHERE workspace_id = $1)::text
|| '/' || (SELECT count(*) FROM outbox WHERE workspace_id = $1)::text || '/' || c.version::text || '/' || c.updated_at::text || '/' || c.name FROM customers c WHERE c.id = $2`, r.ws, id).Scan(&s)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// R4-3, R5-2: each scenario returns exactly its context error (Canceled XOR DeadlineExceeded), never an application problem (also not one wrapping a context
// error), and leaves the customer row, audit_log, audit_payloads and outbox exactly as they were.
func TestCancellationAndDeadlinesAreContextErrors(t *testing.T) {
	r := newRig(t, "cancel2", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	cancelled, cancel := context.WithCancel(r.ctx)
	cancel()
	expired, cancel2 := context.WithDeadline(r.ctx, time.Now().Add(-time.Second))
	defer cancel2()
	for name, tc := range map[string]struct {
		ctx          context.Context
		canceled, dl bool
	}{"cancelled before": {cancelled, true, false}, "expired deadline": {expired, false, true}} {
		before := r.snap(t, c.ID())
		_, err := r.svc.Update(tc.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(7), Name: ptr("Changed")})
		if errors.Is(err, context.Canceled) != tc.canceled || errors.Is(err, context.DeadlineExceeded) != tc.dl || isApp(err) {
			t.Errorf("%s: %v", name, err)
		}
		if after := r.snap(t, c.ID()); after != before {
			t.Errorf("%s: state changed\n%s\n%s", name, before, after)
		}
	}
}

// Cancelled DURING the lock wait: a second connection holds the row; the PATCH is seen waiting in pg_locks (bounded poll), then its context is cancelled.
func TestCancellationDuringTheLockWait(t *testing.T) {
	l := newLockRig(t, "cancelwait")
	r := l.r
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	before := r.snap(t, c.ID())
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
	if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || isApp(err) {
		t.Fatalf("want context.Canceled only (not DeadlineExceeded) and no application problem, got %v", err)
	}
	if after := r.snap(t, c.ID()); after != before {
		t.Fatalf("state changed\n%s\n%s", before, after)
	}
}
