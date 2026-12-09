//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// F02-48: fixed ids of the identity test graph. Two workspaces (wsA, wsB), per workspace an owner, a developer and a customer, with their roles.
var (
	uOwnA, uDevA, uOwnB = uuid.MustParse("00000000-0000-0000-0000-0000000000a1"), uuid.MustParse("00000000-0000-0000-0000-0000000000a2"), uuid.MustParse("00000000-0000-0000-0000-0000000000b1")
	uCusA               = uuid.MustParse("00000000-0000-0000-0000-0000000000a3")
	rOwnA, rDevA, rCusA = uuid.MustParse("00000000-0000-0000-0000-0000000000c1"), uuid.MustParse("00000000-0000-0000-0000-0000000000c2"), uuid.MustParse("00000000-0000-0000-0000-0000000000c3")
	rOwnB, rDevB        = uuid.MustParse("00000000-0000-0000-0000-0000000000d1"), uuid.MustParse("00000000-0000-0000-0000-0000000000d2")
)

var seedTeam = uuid.MustParse("00000000-0000-0000-0000-0000000000e1")

// seedParents gives the platform suites the parents of the keys F02-48 added: the two workspaces, one system user and one team of wsA.
func (e *env) seedParents(t testing.TB) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, q := range []string{
		`SET LOCAL session_replication_role = replica`,
		`INSERT INTO workspaces (id, slug, name) VALUES ('` + wsA.String() + `', 'ws-a', 'A'), ('` + wsB.String() + `', 'ws-b', 'B')`,
		`INSERT INTO users (id, email, name, claimed_at) VALUES ('00000000-0000-0000-0000-0000000000f1', 'system@example.test', 'System', now())`,
		`INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ('` + seedTeam.String() + `', '` + wsA.String() + `', 'SEED', 'Seed', 'a')`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatalf("seed parents: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// countOrDenied counts rows inside a savepoint; denied is true when the role has no privilege on the table.
func countOrDenied(t testing.TB, tx pgx.Tx, sql string, args ...any) (n int, denied bool) {
	t.Helper()
	ctx := context.Background()
	_, _ = tx.Exec(ctx, `SAVEPOINT cd`)
	err := tx.QueryRow(ctx, sql, args...).Scan(&n)
	if err != nil {
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT cd`)
		if sqlState(err) == "42501" {
			return 0, true
		}
		t.Fatalf("%s: %v", sql, err)
	}
	return n, false
}

type idStep struct {
	sql  string
	args []any
}

// seedIdentity creates the graph as the superuser (no RLS), on top of nothing else.
func (e *env) seedIdentity(t testing.TB) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	steps := []idStep{
		{`INSERT INTO users (id, email, name, claimed_at) VALUES ($1, 'oa@example.test', 'Owner A', now()), ($2, 'da@example.test', 'Dev A', now()), ($3, 'ob@example.test', 'Owner B', now()), ($4, 'ca@example.test', 'Cust A', now())`,
			[]any{uOwnA, uDevA, uOwnB, uCusA}},
		{`INSERT INTO workspaces (id, slug, name) VALUES ($1, 'ws-a', 'A') ON CONFLICT DO NOTHING`, []any{wsA}},
		{`INSERT INTO workspaces (id, slug, name) VALUES ($1, 'ws-b', 'B') ON CONFLICT DO NOTHING`, []any{wsB}},
		{`INSERT INTO roles (id, workspace_id, system_key, name, member_type, is_protected, sort_key) VALUES ($1, $2, 'owner', 'Owner', 'internal', true, 'a'), ($3, $2, 'developer', 'Developer', 'internal', false, 'b'), ($4, $2, 'customer_user', 'Customer', 'customer', false, 'c')`,
			[]any{rOwnA, wsA, rDevA, rCusA}},
		{`INSERT INTO roles (id, workspace_id, system_key, name, member_type, is_protected, sort_key) VALUES ($1, $2, 'owner', 'Owner', 'internal', true, 'a'), ($3, $2, 'developer', 'Developer', 'internal', false, 'b')`,
			[]any{rOwnB, wsB, rDevB}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), $1, $2, 'internal', $3), (gen_random_uuid(), $1, $4, 'internal', $5)`, []any{wsA, uOwnA, rOwnA, uDevA, rDevA}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), $1, $2, 'customer', $3)`, []any{wsA, uCusA, rCusA}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), $1, $2, 'internal', $3)`, []any{wsB, uOwnB, rOwnB}},
	}
	for i, s := range steps {
		if _, err := su.Exec(context.Background(), s.sql, s.args...); err != nil {
			t.Fatalf("identity seed step %d: %v", i, err)
		}
	}
}

// ctxApp opens a transaction as draqen_app with the full request context (workspace, user, member type, admin flag).
func ctxApp(e *env, t testing.TB, ws, user uuid.UUID, admin bool) (pgx.Tx, func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.conn(t, "draqen_app", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var u any
	if user != uuid.Nil {
		u = user
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user', NULL, $3)`, ws, u, admin); err != nil {
		t.Fatalf("context: %v", err)
	}
	return tx, func() { _ = tx.Rollback(ctx) }
}

func countIn(t testing.TB, tx pgx.Tx, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// expectStates runs each statement in a savepoint of tx and compares the SQLSTATE ("" = accepted).
func expectStates(t *testing.T, tx pgx.Tx, cases []idCase) {
	t.Helper()
	for _, c := range cases {
		if _, st := try(tx, c.sql, c.args...); st != c.state {
			t.Errorf("%s: state %q, want %q", c.name, st, c.state)
		}
	}
}

type idCase struct {
	name, sql, state string
	args             []any
}

func ic(name, state, sql string, args ...any) idCase { return idCase{name, sql, state, args} }

var _ = fmt.Sprint
