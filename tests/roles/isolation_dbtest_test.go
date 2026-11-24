//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// N01: with context A, every tenant relation (partitions included) is attacked three ways, and each outcome is counted separately: refused by
// privilege, answered zero foreign rows, or leaked. Seeds must exist for both workspaces, so a zero is never vacuous.
func TestAppContextIsolationEveryTenantRelation(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for tbl := range seeds {
		var a, b int
		if err := su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM public.`+tbl, wsA, wsB).Scan(&a, &b); err != nil || a != 1 || b != 1 {
			t.Fatalf("seed of %s: A=%d B=%d %v", tbl, a, b, err)
		}
	}
	app := e.conn(t, "draqen_app", "draqen")
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatal(err)
	}
	var denied, zero, ownRead, leaks, writeRefused int
	for _, tbl := range e.tenantTables(t) {
		var n int
		_, _ = tx.Exec(ctx, `SAVEPOINT r`)
		err := tx.QueryRow(ctx, `SELECT count(*) FROM public.`+tbl+` WHERE workspace_id = $1`, wsB).Scan(&n)
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT r`)
		switch {
		case sqlState(err) == "42501":
			denied++
		case err != nil:
			t.Fatalf("%s: %v", tbl, err)
		case n != 0:
			leaks++
			t.Errorf("context A reads %d rows of B in %s", n, tbl)
		default:
			zero++
			_, _ = tx.Exec(ctx, `SAVEPOINT r`)
			var own int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.`+tbl+` WHERE workspace_id = $1`, wsA).Scan(&own); err == nil && own > 0 {
				ownRead++
			}
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT r`)
		}
		for _, w := range []string{`DELETE FROM public.` + tbl + ` WHERE workspace_id = $1`, `UPDATE public.` + tbl + ` SET workspace_id = workspace_id WHERE workspace_id = $1`} {
			if rows, st := savepointAttempt(t, tx, w, wsB); st == "" && rows != 0 {
				leaks++
				t.Errorf("context A affected %d rows of B: %s", rows, w)
			} else if st == "42501" {
				writeRefused++
			}
		}
	}
	seedWrites, foreignRefused, foreignLeaks := seedInsertAttempts(t, tx)
	leaks += foreignLeaks
	if leaks != 0 || ownRead < 10 || foreignRefused != len(seeds) {
		t.Errorf("leaks=%d own-readable=%d foreign inserts refused=%d of %d", leaks, ownRead, foreignRefused, len(seeds))
	}
	t.Logf("context A over %d relations: %d refused by privilege, %d zero foreign rows (%d with own rows readable), %d write attempts refused by privilege, %d seeded tables accepted an own-workspace insert, %d foreign inserts refused",
		denied+zero, denied, zero, ownRead, writeRefused, seedWrites, foreignRefused)
}

// savepointAttempt runs one statement inside a savepoint and rolls it back: affected rows, or the SQLSTATE of the refusal.
func savepointAttempt(t *testing.T, tx pgx.Tx, sql string, args ...any) (rows int64, state string) {
	t.Helper()
	ctx := context.Background()
	if _, err := tx.Exec(ctx, `SAVEPOINT a`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT a`) }()
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, sqlState(err)
	}
	return tag.RowsAffected(), ""
}

// seedInsertAttempts inserts a row for B (must be refused) and for A (counted) into every seeded table under context A.
func seedInsertAttempts(t *testing.T, tx pgx.Tx) (seedWrites, foreignRefused, leaks int) {
	t.Helper()
	for tbl, q := range seeds {
		if _, st := savepointAttempt(t, tx, q, wsB); st == "" {
			leaks++
			t.Errorf("context A inserted a row for B into %s", tbl)
		} else if st == "42501" {
			foreignRefused++
		}
		if _, st := savepointAttempt(t, tx, q, wsA); st == "" {
			seedWrites++
		}
	}
	return seedWrites, foreignRefused, leaks
}
