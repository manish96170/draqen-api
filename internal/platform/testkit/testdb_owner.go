package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// OwnerConn is a connection of this clone as the schema owner (draqen_migrate) for a test that must prove a deploy-time step run by the
// migration principal (the settings registry sync, F00-U20). It is closed with the test. Never use it for a tenant path: the tenant runs as
// draqen_app. Additive export, no spec name (owner question).
func (d *TestDB) OwnerConn(t testing.TB) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cn, err := pgx.Connect(ctx, d.c.migrateDSN(d.Name))
	if err != nil {
		t.Fatal("testdb: owner connection failed")
	}
	t.Cleanup(func() { _ = cn.Close(context.WithoutCancel(ctx)) })
	return cn
}
