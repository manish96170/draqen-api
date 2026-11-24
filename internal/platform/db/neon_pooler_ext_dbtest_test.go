//go:build dbtest

package db_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var execModes = map[string]pgx.QueryExecMode{"cache_describe": pgx.QueryExecModeCacheDescribe, "exec": pgx.QueryExecModeExec,
	"simple": pgx.QueryExecModeSimpleProtocol, "cache_statement": pgx.QueryExecModeCacheStatement}

func openVia(t *testing.T, dsn string, mode pgx.QueryExecMode) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid DSN (value withheld)")
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.DefaultQueryExecMode = mode
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal("pool open failed")
	}
	t.Cleanup(p.Close)
	return p
}

// inTenant runs fn in one transaction with the tenant GUC set transaction-locally, as the product's set_context does. The real migrated
// schema (db/migrations/platform) has the tables and ws_isolation policies; app.set_context itself is in no merged migration yet.
func inTenant(ctx context.Context, p *pgxpool.Pool, ws uuid.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

// isolation drives two client pools (A, B) on one shared server connection and returns the first isolation violation seen.
func isolation(p *pgxpool.Pool, q *pgxpool.Pool, wsA, wsB uuid.UUID) error {
	ctx := context.Background()
	for _, c := range []struct {
		p  *pgxpool.Pool
		ws uuid.UUID
	}{{p, wsA}, {q, wsB}} {
		err := inTenant(ctx, c.p, c.ws, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO workspace_sync (workspace_id) VALUES ($1) ON CONFLICT DO NOTHING", c.ws)
			return err
		})
		if err != nil {
			return fmt.Errorf("seed failed (sqlstate %s)", sqlstate(err))
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, c := range []struct {
		p  *pgxpool.Pool
		ws uuid.UUID
	}{{p, wsA}, {q, wsB}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				err := inTenant(ctx, c.p, c.ws, func(tx pgx.Tx) error {
					var n int
					var other int
					if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '7s'"); err != nil {
						return err
					}
					if err := tx.QueryRow(ctx, "SELECT count(*), count(*) FILTER (WHERE workspace_id <> $1) FROM workspace_sync", c.ws).Scan(&n, &other); err != nil {
						return err
					}
					if n != 1 || other != 0 {
						return fmt.Errorf("tenant %s saw %d rows, %d of another tenant", c.ws, n, other)
					}
					return nil
				})
				if err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return err
	}
	var to, ws string
	err := q.QueryRow(ctx, "SELECT current_setting('statement_timeout'), coalesce(current_setting('app.workspace_id', true), '')").Scan(&to, &ws)
	if err != nil || to == "7s" || ws != "" {
		return fmt.Errorf("transaction-local state survived the transaction (statement_timeout %q, workspace %q)", to, ws)
	}
	return nil
}

func sqlstate(err error) string {
	if pe, ok := err.(interface{ SQLState() string }); ok {
		return pe.SQLState()
	}
	return ""
}

// The matrix of the platform-kit contract (F00 section 8, item 8): every exec mode over PgBouncer 1.22 with max_prepared_statements=1000,
// on the REAL migrated schema, as the app role.
func TestPoolerTenantIsolationOnRealMigrations(t *testing.T) {
	d := testkit.NewDB(t)
	bdsn := startBouncer(t, d.DSN())
	for name, mode := range execModes {
		t.Run(name, func(t *testing.T) {
			if err := isolation(openVia(t, bdsn, mode), openVia(t, bdsn, mode), uuid.New(), uuid.New()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Mutation: a policy that no longer isolates tenants must make the same suite FAIL (the suite can detect a real policy regression).
func TestPoolerSuiteDetectsPolicyRegression(t *testing.T) {
	d := testkit.NewDB(t)
	bdsn := startBouncer(t, d.DSN())
	d.OwnerExec(t, "ALTER POLICY ws_isolation ON workspace_sync USING (true)")
	err := isolation(openVia(t, bdsn, pgx.QueryExecModeCacheDescribe), openVia(t, bdsn, pgx.QueryExecModeCacheDescribe), uuid.New(), uuid.New())
	d.OwnerExec(t, "ALTER POLICY ws_isolation ON workspace_sync USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)")
	if err == nil {
		t.Fatal("a USING (true) policy was not detected")
	}
}

// The hazard neonlint guards: a session-level SET survives into the next client of the shared server connection, SET LOCAL does not.
func TestPoolerSessionSetLeaksLocalDoesNot(t *testing.T) {
	d := testkit.NewDB(t)
	bdsn := startBouncer(t, d.DSN())
	ctx := context.Background()
	a, b := openVia(t, bdsn, pgx.QueryExecModeCacheDescribe), openVia(t, bdsn, pgx.QueryExecModeCacheDescribe)
	get := func(p *pgxpool.Pool, key string) string {
		var s string
		if err := p.QueryRow(ctx, "SELECT coalesce(current_setting($1, true), '')", key).Scan(&s); err != nil {
			t.Fatalf("query failed: sqlstate %q", sqlstate(err))
		}
		return s
	}
	if _, err := a.Exec(ctx, "SET search_path = pg_catalog"); err != nil {
		t.Fatal(err)
	}
	if got := get(b, "search_path"); got != "pg_catalog" {
		t.Fatalf("expected the session SET to leak through transaction pooling (that is why neonlint bans it), got %q", got)
	}
	if _, err := a.Exec(ctx, "RESET search_path"); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, a, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "SET LOCAL search_path = pg_catalog"); return err }); err != nil {
		t.Fatal(err)
	}
	if got := get(b, "search_path"); got == "pg_catalog" {
		t.Fatalf("SET LOCAL leaked: %q", got)
	}
}
