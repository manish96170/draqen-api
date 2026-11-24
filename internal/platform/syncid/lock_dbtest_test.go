package syncid_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

const (
	ws  = "11111111-1111-4111-8111-111111111111"
	ws2 = "22222222-2222-4222-8222-222222222222"
)

// ownerGrant is a declared owner step: the roles migration (F27-I02 and U58) owns the real EXECUTE grant and is not on main yet, so the
// app role cannot call ops.next_sync_id with the shipped grants alone. That end-to-end permission is NOT DONE here.
const ownerGrant = "GRANT EXECUTE ON FUNCTION ops.next_sync_id(int) TO draqen_app"

func begin(t *testing.T, d *testkit.TestDB, workspace string) pgx.Tx {
	t.Helper()
	tx, err := d.Pool().Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(context.Background(), "SELECT set_config('app.workspace_id', $1, true), set_config('lock_timeout', '300ms', true)", workspace); err != nil {
		t.Fatal(err)
	}
	return tx
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// Without the owner step the app role is refused (42501): the passing tests below prove the function, not the shipped permissions.
func TestAppRoleNeedsTheRolesMigrationGrant(t *testing.T) {
	d := testkit.NewDB(t)
	var v int64
	if err := begin(t, d, ws).QueryRow(context.Background(), "SELECT ops.next_sync_id(1)").Scan(&v); sqlState(err) != "42501" {
		t.Fatalf("expected permission denied without the grant, got %v", err)
	}
}

// Allocation reads the workspace from the GUC (two workspaces do not share a counter), reserves one range per call, and holds the
// workspace_sync row lock until commit: the same waiting backend is observed blocked, then resumes and gets the next id.
func TestAllocationHoldsWorkspaceSyncLockUntilCommit(t *testing.T) {
	d := testkit.NewDBWith(t, testkit.Options{OwnerSQL: ownerGrant})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, b := begin(t, d, ws), begin(t, d, ws)
	var one, five int64
	if err := a.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&one); err != nil {
		t.Fatalf("allocation failed: %v", err)
	}
	if err := a.QueryRow(ctx, "SELECT ops.next_sync_id(5)").Scan(&five); err != nil || one != 1 || five != 6 {
		t.Fatalf("ids %d %d (%v): n=1 returns the id, n=5 reserves one range and returns its last id", one, five, err)
	}
	other := begin(t, d, ws2)
	var o int64
	if err := other.QueryRow(ctx, "SELECT ops.next_sync_id(3)").Scan(&o); err != nil || o != 3 {
		t.Fatalf("another workspace has its own counter: %d %v", o, err)
	}
	var v int64
	if err := b.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&v); sqlState(err) != "55P03" {
		t.Fatalf("the second allocation of the workspace must wait for the first transaction and time out with 55P03, got %v", err)
	}
	waiter := begin(t, d, ws)
	waitUntilBlocked(t, ctx, d, waiter, func() error {
		_, err := waiter.Exec(ctx, "SET LOCAL lock_timeout = 0")
		if err != nil {
			return err
		}
		var next int64
		if err := waiter.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&next); err != nil || next != 7 {
			return errors.Join(err, errors.New("the waiter must get id 7 after the first commit"))
		}
		return nil
	}, a.Commit)
}

func waitUntilBlocked(t *testing.T, ctx context.Context, d *testkit.TestDB, w pgx.Tx, run func() error, release func(context.Context) error) {
	t.Helper()
	var pid int
	if err := w.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- run() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var blocked bool
		if err := d.Pool().QueryRow(ctx, "SELECT cardinality(pg_blocking_pids($1)) > 0", pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the second backend was never observed blocked")
		}
	}
	select {
	case err := <-done:
		t.Fatalf("the waiter finished before the first commit: %v", err)
	default:
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("the waiter did not resume after the commit")
	}
}

// The SQL function enforces the same bounds as MaxRange (22023 above it).
func TestSQLBoundsMatchMaxRange(t *testing.T) {
	d := testkit.NewDBWith(t, testkit.Options{OwnerSQL: ownerGrant})
	var v int64
	if err := begin(t, d, ws2).QueryRow(context.Background(), "SELECT ops.next_sync_id(100000)").Scan(&v); err != nil || v != 100000 {
		t.Fatalf("the maximum range: %d %v", v, err)
	}
	if err := begin(t, d, ws).QueryRow(context.Background(), "SELECT ops.next_sync_id(100001)").Scan(&v); sqlState(err) != "22023" {
		t.Fatalf("above the maximum: %v", err)
	}
}
