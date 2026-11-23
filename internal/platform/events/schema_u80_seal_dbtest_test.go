//go:build dbtest

package events

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestU80SealGuardNeedsAllChainColumnsAtOnce(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws1.String()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(ctx, "SELECT audit.write('a', 'log', 'success', NULL, NULL, '{}')"); err != nil {
			t.Fatal(err)
		}
	}
	h := "sha256('a')"
	for name, set := range map[string]string{
		"sealed_at only":        "sealed_at = now()",
		"seq only":              "workspace_seq = 1",
		"row_hash only":         "row_hash = " + h,
		"no sealed_at":          "workspace_seq = 1, row_hash = " + h,
		"no row_hash":           "workspace_seq = 1, sealed_at = now()",
		"no seq":                "row_hash = " + h + ", sealed_at = now()",
		"seq 2 without prev":    "workspace_seq = 2, row_hash = " + h + ", sealed_at = now()",
		"short prev":            "workspace_seq = 2, prev_hash = '\\x01', row_hash = " + h + ", sealed_at = now()",
		"seq zero":              "workspace_seq = 0, row_hash = " + h + ", sealed_at = now()",
		"no-op":                 "action = action",
		"seal and change field": "workspace_seq = 1, row_hash = " + h + ", sealed_at = now(), outcome = 'denied'",
	} {
		if _, err := tx.Exec(ctx, "SAVEPOINT p"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "UPDATE audit_log SET "+set+" WHERE id = (SELECT id FROM audit_log ORDER BY id LIMIT 1)"); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT p"); err != nil {
			t.Fatal(err)
		}
	}
	seal := "UPDATE audit_log SET workspace_seq = 1, row_hash = " + h + ", sealed_at = now() WHERE id = (SELECT id FROM audit_log ORDER BY id LIMIT 1)"
	if _, err := tx.Exec(ctx, seal); err != nil {
		t.Fatalf("the complete first seal was refused: %v", err)
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT r"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, seal); err == nil {
		t.Error("a sealed row was sealed again")
	}
}

func TestU80NextSyncIDRejectsBadCountsInSQL(t *testing.T) {
	admin, dsn := startPG(t)
	tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
		var first int64
		if err := tx.QueryRow(ctx, "SELECT ops.next_sync_id(5)").Scan(&first); err != nil || first != 5 {
			t.Fatalf("first range %d (err %v)", first, err)
		}
		for _, n := range []string{"0", "-1", "NULL", "100001"} {
			if _, err := tx.Exec(ctx, "SAVEPOINT n"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "SELECT ops.next_sync_id("+n+")"); err == nil || !strings.Contains(err.Error(), "between 1 and") {
				t.Errorf("next_sync_id(%s) accepted or wrong error: %v", n, err)
			}
			if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT n"); err != nil {
				t.Fatal(err)
			}
		}
		var next int64
		if err := tx.QueryRow(ctx, "SELECT ops.next_sync_id()").Scan(&next); err != nil || next != 6 {
			t.Fatalf("counter after the refusals is %d (err %v), want 6", next, err)
		}
	})
}
