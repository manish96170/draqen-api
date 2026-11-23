//go:build dbtest

package events

import (
	"context"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"testing"
)

func TestWithTxAutomaticallyFlushes(t *testing.T) {
	admin, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	if err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		return Begin(ctx, tx, UnitOpts{}).Emit(ctx, evt("issue.created", newID()))
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("successful WithTx silently lost staged event: outbox rows=%d", n)
	}
}

func TestWithTxImplicitAliasFlushAndFlushFailureRollsBack(t *testing.T) {
	admin, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	if err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		e := evt("role.published", newID())
		e.Audit = &AuditRow{}
		return From(tx).Emit(ctx, e)
	}); err != nil {
		t.Fatal(err)
	}
	var o, a int
	_ = admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM outbox), (SELECT count(*) FROM audit_log)").Scan(&o, &a)
	if o != 1 || a != 1 {
		t.Fatalf("outbox=%d audit=%d", o, a)
	}
	bad := evt("issue.created", newID())
	bad.Issue = &IssueEventRow{}
	err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		return From(tx).Emit(ctx, bad)
	})
	if err == nil {
		t.Fatal("commit must be refused when the flush cannot run")
	}
	_ = admin.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&o)
	if o != 1 {
		t.Fatalf("refused commit left rows: %d", o)
	}
}
