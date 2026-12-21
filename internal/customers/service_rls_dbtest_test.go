//go:build dbtest

package customers_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// RULE-9 at the database: the app role sees only the rows of the workspace of its transaction, and cannot insert into another workspace, whatever the
// service does. The row of the other workspace is there (the owner counts it) and invisible.
func TestRowLevelSecurityIsolatesWorkspaces(t *testing.T) {
	r := newRig(t, "rls", people)
	other, _, cust := r.second(t, "rls2", "Other Workspace Co")
	r.insertRaw(t, "Mine", "")
	count := func(ws uuid.UUID) (n int) {
		err := r.h.WithTx(bg, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM customers`).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(r.ws) != 1 || count(other) != 1 {
		t.Fatalf("each workspace sees exactly its own row: %d %d", count(r.ws), count(other))
	}
	err := r.h.WithTx(bg, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO customers (id, workspace_id, name, slug) VALUES (gen_random_uuid(), $1, 'Smuggled', 'smuggled')`, other)
		return err
	})
	if err == nil {
		t.Fatal("an insert into another workspace must be refused")
	}
	var n int
	err = r.h.WithTx(bg, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customers SET name = 'Hijacked' WHERE id = $1`, cust)
		n = int(tag.RowsAffected())
		return err
	})
	if err != nil || n != 0 {
		t.Fatalf("an update of another workspace's row must touch nothing: %v %d", err, n)
	}
}
