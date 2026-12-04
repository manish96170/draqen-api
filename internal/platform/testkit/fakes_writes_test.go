package testkit

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// F00-U66 round 2 (R2-N02): like the real WithTx, the fake marks every transaction that is not read-only as writing.
func TestFakeDBMarksWritingTransactions(t *testing.T) {
	d := &DB{}
	got := map[string]bool{}
	read := func(name string) func(context.Context, db.Tx) error {
		return func(c context.Context, _ db.Tx) error { ti, _ := db.TxInfoFrom(c); got[name] = ti.Writes; return nil }
	}
	_ = d.WithTx(context.Background(), db.TxOptions{}, read("default"))
	_ = d.WithTx(context.Background(), db.TxOptions{ReadOnly: true}, read("read-only"))
	_ = d.WithTx(context.Background(), db.TxOptions{System: true, Workspace: [16]byte{1}}, read("system"))
	_ = d.Read(context.Background(), func(c context.Context, _ db.Querier) error {
		ti, _ := db.TxInfoFrom(c)
		got["Read"] = ti.Writes
		return nil
	})
	if !got["default"] || got["read-only"] || !got["system"] || got["Read"] {
		t.Fatalf("Writes by mode: %v", got)
	}
}
