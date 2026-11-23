//go:build dbtest

package migrate

import (
	"context"
	"errors"
	"testing"
)

func TestNoTxDownFailureLeavesDirtyRecord(t *testing.T) {
	ctx := context.Background()
	st, c := openStore(t, startPG(t))
	hdr := "-- +module: issues\n-- +phase: expand\n-- +notx\n-- +goose Up\n"
	files := map[string]string{
		"issues/20260301000000_t.sql": "-- +module: issues\n-- +phase: expand\n-- +goose Up\nCREATE TABLE dn_t (id int);\n",
		"issues/20260302000000_i.sql": hdr + "CREATE INDEX CONCURRENTLY dn_a ON dn_t (id);\n-- +goose Down\nDROP INDEX CONCURRENTLY dn_a;\nDROP INDEX CONCURRENTLY dn_missing;\n",
	}
	r, err := New(st, platformTree(t, files), Options{Release: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Down(ctx, 1); err == nil {
		t.Fatal("expected the second DROP to fail")
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE version = 20260302000000 AND dirty`); n != 1 {
		t.Fatalf("a half-reverted notx file must stay dirty, got %d", n)
	}
	if _, err = r.Up(ctx); !errors.Is(err, ErrDirty) {
		t.Fatalf("Up must be blocked: %v", err)
	}
}
