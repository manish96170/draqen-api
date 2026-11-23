//go:build dbtest

package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestIntegrationContextNeverLeaksAcrossTransactions(t *testing.T) {
	admin, dsn := startPG(t)
	ws, user := uuid.New(), uuid.New()
	seed := []struct {
		sql  string
		args []any
	}{{"INSERT INTO ws VALUES ($1, 5)", []any{ws}}, {"INSERT INTO members VALUES ($1, $2, 8)", []any{ws, user}}, {"INSERT INTO items VALUES ($1, 1)", []any{ws}}}
	for _, q := range seed {
		if _, err := admin.Exec(context.Background(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	modes := map[string]pgx.QueryExecMode{"cache_describe": pgx.QueryExecModeCacheDescribe, "exec": pgx.QueryExecModeExec,
		"simple": pgx.QueryExecModeSimpleProtocol, "cache_statement": pgx.QueryExecModeCacheStatement}
	for name, em := range modes {
		t.Run(name, func(t *testing.T) {
			d := openPG(t, dsn, em)
			ctx := actorCtx(ws, user)
			err := d.WithTx(ctx, TxOptions{}, func(c context.Context, tx Tx) error {
				ti, _ := TxInfoFrom(c)
				if ti.Epochs.Roles != 5 || ti.Epochs.Subject != 8 {
					t.Errorf("epochs: %+v", ti.Epochs)
				}
				var n int
				if err := tx.QueryRow(c, "SELECT count(*) FROM items").Scan(&n); err != nil || n != 1 {
					t.Errorf("own rows: %d %v", n, err)
				}
				var st string
				_ = tx.QueryRow(c, "SELECT current_setting('statement_timeout')").Scan(&st)
				if st != "10s" {
					t.Errorf("per-tx statement_timeout: %s", st)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			q, _ := d.(*impl).primary.querier(ctx)
			var wsGUC, st string
			var n int
			_ = q.QueryRow(ctx, "SELECT coalesce(current_setting('app.workspace_id', true), 'unset'), current_setting('statement_timeout')").Scan(&wsGUC, &st)
			if wsGUC != "" && wsGUC != "unset" || st == "10s" {
				t.Fatalf("pool of one: next use sees ws=%q statement_timeout=%s", wsGUC, st)
			}
			if err := q.QueryRow(ctx, "SELECT count(*) FROM items").Scan(&n); err != nil || n != 0 {
				t.Fatalf("bare session must see zero rows: %d %v", n, err)
			}
		})
	}
}

func TestIntegrationReadOnlyRetryPanicAndRoles(t *testing.T) {
	admin, dsn := startPG(t)
	ws, user := uuid.New(), uuid.New()
	d := openPG(t, dsn, pgx.QueryExecModeCacheDescribe)
	ctx := actorCtx(ws, user)
	err := d.Read(ctx, func(c context.Context, q Querier) error {
		_, err := q.Exec(c, "INSERT INTO items VALUES ($1, 2)", ws)
		return err
	})
	if sqlState(err) != "25006" {
		t.Fatalf("a write inside Read must fail with read_only_sql_transaction: %v", err)
	}
	calls, hooks := 0, 0
	err = d.WithTx(ctx, TxOptions{}, func(c context.Context, tx Tx) error {
		calls++
		tx.OnCommit(func(context.Context) { hooks++ })
		if calls <= 2 {
			_, err := tx.Exec(c, "DO $$ BEGIN RAISE EXCEPTION 'x' USING ERRCODE = '40001'; END $$")
			return err
		}
		_, err := tx.Exec(c, "INSERT INTO items VALUES ($1, 3)", ws)
		return err
	})
	if err != nil || calls != 3 || hooks != 1 {
		t.Fatalf("real 40001 retried twice: %v calls=%d hooks=%d", err, calls, hooks)
	}
	func() {
		defer func() { _ = recover() }()
		_ = d.WithTx(ctx, TxOptions{}, func(c context.Context, tx Tx) error {
			_, _ = tx.Exec(c, "INSERT INTO items VALUES ($1, 99)", ws)
			panic("x")
		})
	}()
	var n int
	_ = admin.QueryRow(context.Background(), "SELECT count(*) FROM items WHERE v = 99").Scan(&n)
	if n != 0 {
		t.Fatal("panic must roll back")
	}
	if st := d.Prober().Probe(ctx); !st.Reachable || !strings.HasPrefix(st.ServerVersion, "16") || st.Replica {
		t.Fatalf("%+v", st)
	}
	q, _ := d.(*impl).primary.querier(ctx)
	if err := AssertRoles(ctx, q); err != nil {
		t.Fatalf("clean roles: %v", err)
	}
	_, _ = admin.Exec(context.Background(), "CREATE ROLE draqen_system LOGIN BYPASSRLS")
	if err := AssertRoles(ctx, q); err == nil {
		t.Fatal("a BYPASSRLS draqen_system must fail the check")
	}
}
