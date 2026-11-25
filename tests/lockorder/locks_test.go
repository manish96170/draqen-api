//go:build dbtest

package lockorder

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// A transaction that allocated a sync id holds the workspace_sync row lock until it ends: NOWAIT from a second transaction fails with 55P03
// before the commit and succeeds after it (no sleeps: both outcomes are decided by the lock state).
func TestSyncAllocationHoldsRowLockUntilCommit(t *testing.T) {
	d := newFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := d.Pool().Exec(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	first, err := d.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true), ops.next_sync_id(1)", ws1); err != nil {
		t.Fatal(err)
	}
	if err := first.Commit(ctx); err != nil { // the committed row is what NOWAIT can lock
		t.Fatal(err)
	}
	a, err := d.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Rollback(ctx) }()
	b, err := d.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Rollback(ctx) }()
	for _, tx := range []interface {
		Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	}{a, b} {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Exec(ctx, "SELECT ops.next_sync_id(1)"); err != nil {
		t.Fatal(err)
	}
	const probe = "SELECT 1 FROM workspace_sync WHERE workspace_id = $1 FOR UPDATE NOWAIT"
	var pe *pgconn.PgError
	if _, err := b.Exec(ctx, probe, ws1); !errors.As(err, &pe) || pe.Code != "55P03" {
		t.Fatalf("the allocating transaction must hold the workspace_sync row lock, got %v", err)
	}
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	b2, err := d.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b2.Rollback(ctx) }()
	if _, err := b2.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws1); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.Exec(ctx, probe, ws1); err != nil {
		t.Fatalf("the row lock must be released at commit: %v", err)
	}
}

// The shipped grants (U58 roles migration) must give draqen_app EXECUTE on ops.next_sync_id (end-to-end of U62 M02). U58 is not on main yet:
// the suite above uses a declared owner GRANT. This test skips with the tracked unit id until U58 merges and fails once
// DRAQEN_LOCKORDER_REQUIRE_U58=1 is set (set it in CI when U58 is merged); it then replaces the owner GRANT.
func TestRolesMigrationGrant(t *testing.T) {
	d := testkit.NewDB(t)
	var ok bool
	q := "SELECT has_function_privilege('draqen_app', 'ops.next_sync_id(int)', 'EXECUTE') AND has_function_privilege('draqen_app', 'audit.write(text,text,text,text,uuid,jsonb)', 'EXECUTE')"
	if err := d.Pool().QueryRow(context.Background(), q).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	if ok {
		return
	}
	if os.Getenv("DRAQEN_LOCKORDER_REQUIRE_U58") == "1" {
		t.Fatal("draqen_app has no EXECUTE on ops.next_sync_id or audit.write: the roles migration (F00-U58) is missing")
	}
	t.Skip("NOT DONE until F00-U58 merges: the shipped grants do not give draqen_app EXECUTE (the tests above use a declared owner GRANT)")
}
