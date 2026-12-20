//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// R2-1: a PATCH of an out-of-scope customer whose row another connection holds FOR UPDATE does not wait: it returns the same 404 as a missing id at once.
func TestOutOfScopePatchNeverWaitsForTheRowLock(t *testing.T) {
	a, b := uid("lock/a"), uid("lock/b")
	pe := map[string][]authz.Cell{"am": {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a)}}
	l := newLockRig2(t, "lockoracle", pe)
	r := l.r
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+a.String()+`', ':WS:', 'Alpha', 'alpha'), ('`+b.String()+`', ':WS:', 'Beta', 'beta')`)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, b)
	patch := func(ref string) string {
		ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
		defer cancel()
		_, err := r.svc.Update(ctx, r.actor("am"), customers.UpdateInput{Ref: ref, Name: ptr("X")})
		if errors.Is(err, context.DeadlineExceeded) || err == nil {
			t.Fatalf("%s: the patch blocked or succeeded: %v", ref, err)
		}
		return problem(t, err)
	}
	locked, missing := patch(b.String()), patch(uuid.NewString())
	if locked != missing || patch("beta") != missing {
		t.Fatalf("bodies differ:\n%s\n%s", locked, missing)
	}
	l.exec(t, `ROLLBACK`)
}

// R2-2: a failure of the read behind a stale-version 409 is returned as that failure, not masked as a 409.
type failingGet struct {
	customers.PgStore
	calls int
	err   error
}

func (f *failingGet) Get(ctx context.Context, q db.Querier, v visibility.Composer, a reqctx.Actor, ref string) (customers.Customer, error) {
	if f.calls++; f.calls >= 3 {
		return customers.Customer{}, f.err
	}
	return f.PgStore.Get(ctx, q, v, a, ref)
}

// errBoom is a realistic driver error: a connection failure (SQLSTATE 08006), not a typed 403/404.
var errBoom error = &pgconn.PgError{Code: "08006", Message: "connection failure"}

func TestConflictDoesNotMaskInfrastructureErrors(t *testing.T) {
	r := newRig(t, "boom", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	az, ld := realAuth(r.ws, people)
	svc, err := customers.New(r.h, az, r.visFor(az, ld), r.entFor(), &failingGet{err: errBoom}, uuid.New, customers.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(7), Name: ptr("X")})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "08006" {
		t.Fatalf("want the infrastructure error, got %v", err)
	}
}

// Stale cursor: a cursor row that exists but is invisible to the actor (soft-deleted, so the composed predicate hides it) and one that is gone from the table
// give the identical 422 body.
func TestStaleCursorBodiesAreIdentical(t *testing.T) {
	r := newRig(t, "stale", people)
	r.seedList(t, 8)
	q := customers.ListQuery{First: 2}
	p1, err := r.svc.List(r.ctx, r.actor("admin"), q)
	if err != nil {
		t.Fatal(err)
	}
	q.After = *p1.PageInfo.EndCursor
	last := p1.Nodes[1].ID()
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE id = '`+last.String()+`'`)
	_, invisible := r.svc.List(r.ctx, r.actor("admin"), q)
	r.owner(t, `DELETE FROM customers WHERE id = '`+last.String()+`'`)
	_, gone := r.svc.List(r.ctx, r.actor("admin"), q)
	if code(invisible) != customers.CodeCursorStale || problem(t, invisible) != problem(t, gone) {
		t.Fatalf("bodies differ:\n%v\n%v", invisible, gone)
	}
}

// R3-5: a cancelled context in the conflict-read path propagates as a context error, never as a 409.
func TestConflictPropagatesACancelledContext(t *testing.T) {
	r := newRig(t, "cancel", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	az, ld := realAuth(r.ws, people)
	ctx, cancel := context.WithCancel(r.ctx)
	svc, err := customers.New(r.h, az, r.visFor(az, ld), r.entFor(), &failingGet{err: context.Canceled}, uuid.New, customers.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = cancel
	_, err = svc.Update(ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(7), Name: ptr("X")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}
