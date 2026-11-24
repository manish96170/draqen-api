package syncid_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

const ws = "11111111-1111-4111-8111-111111111111"

func begin(t *testing.T, d *testkit.TestDB) pgx.Tx {
	t.Helper()
	tx, err := d.Pool().Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(context.Background(), "SELECT set_config('app.workspace_id', $1, true), set_config('lock_timeout', '300ms', true)", ws); err != nil {
		t.Fatal(err)
	}
	return tx
}

// Allocation reads the workspace from the GUC, hands out one range per call and holds the workspace_sync row lock until commit, so a
// second transaction of the same workspace waits (lock-order step 8 is last because it is the contended row).
func TestAllocationHoldsWorkspaceSyncLockUntilCommit(t *testing.T) {
	// The EXECUTE grant is the roles migration's job (not on main yet): a declared owner step, the function body and RLS are the real ones.
	d := testkit.NewDBWith(t, testkit.Options{OwnerSQL: "GRANT EXECUTE ON FUNCTION ops.next_sync_id(int) TO draqen_app"})
	ctx := context.Background()
	a, b := begin(t, d), begin(t, d)
	var one, five int64
	if err := a.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&one); err != nil {
		t.Fatalf("allocation failed: %v", err)
	}
	if err := a.QueryRow(ctx, "SELECT ops.next_sync_id(5)").Scan(&five); err != nil || one != 1 || five != 6 {
		t.Fatalf("ids %d %d (%v): n=1 returns the id, n=5 reserves one range and returns its last id", one, five, err)
	}
	start := time.Now()
	var blocked int64
	err := b.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&blocked)
	if err == nil || time.Since(start) < 250*time.Millisecond {
		t.Fatalf("a second allocation of the workspace must wait for the first transaction (err %v after %v)", err, time.Since(start))
	}
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	c := begin(t, d)
	var next int64
	if err := c.QueryRow(ctx, "SELECT ops.next_sync_id(1)").Scan(&next); err != nil || next != 7 {
		t.Fatalf("after commit the next id is 7, got %d (%v)", next, err)
	}
	var other string
	if err := c.QueryRow(ctx, "SELECT current_setting('app.workspace_id', true)").Scan(&other); err != nil || other != ws {
		t.Fatalf("workspace comes from the GUC: %q %v", other, err)
	}
}

func TestOutOfRangeRefusedBeforeTheDatabase(t *testing.T) {
	if _, err := syncid.NextSyncID(context.Background(), nil, syncid.MaxRange+1); err == nil {
		t.Fatal("range above MaxRange accepted")
	}
}
