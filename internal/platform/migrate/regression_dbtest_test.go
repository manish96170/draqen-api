//go:build dbtest

package migrate

import (
	"context"
	"testing"
)

func TestRegressionInvalidConcurrentIndexRepair(t *testing.T) {
	ctx := context.Background()
	st, c := openStore(t, startPG(t))
	if _, err := c.Exec(ctx, `CREATE TABLE review_t (id int); INSERT INTO review_t VALUES (1),(1)`); err != nil {
		t.Fatal(err)
	}
	hdr := "-- +module: issues\n-- +phase: expand\n-- +notx\n-- +goose Up\n"
	tr := platformTree(t, map[string]string{"issues/20260301000000_idx.sql": hdr + "CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS review_idx ON review_t (id);"})
	r, err := New(st, tr, Options{Release: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Up(ctx); err == nil {
		t.Fatal("expected duplicate unique index failure")
	}
	if _, err = c.Exec(ctx, `DELETE FROM review_t WHERE ctid IN (SELECT ctid FROM review_t LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Repair(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var valid bool
	if err := c.QueryRow(ctx, `SELECT indisvalid FROM pg_index WHERE indexrelid='review_idx'::regclass`).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Fatal("runner reports migration successful but index remains INVALID")
	}
}
