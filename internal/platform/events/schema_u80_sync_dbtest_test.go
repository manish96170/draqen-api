//go:build dbtest

package events

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestU80NextSyncIDRangeRollbackAndNoDirectWrite(t *testing.T) {
	admin, dsn := startPG(t)
	var first, second, ranged int64
	tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
		if err := tx.QueryRow(ctx, "SELECT ops.next_sync_id(), ops.next_sync_id(), ops.next_sync_id(5)").Scan(&first, &second, &ranged); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SAVEPOINT d"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "UPDATE workspace_sync SET last_sync_id = 0"); err == nil {
			t.Error("draqen_app updated workspace_sync directly")
		}
	})
	if first != 1 || second != 2 || ranged != 7 {
		t.Fatalf("ids %d %d %d, want 1 2 7", first, second, ranged)
	}
	var n int
	if err := admin.QueryRow(context.Background(), "SELECT count(*) FROM workspace_sync").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a rolled-back allocation left %d rows (err %v)", n, err)
	}
}
