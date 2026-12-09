//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F02-48 step 17: tenant isolation of the identity tables on the real role. Context A reads and writes only its own rows, a bare session and an empty
// context read nothing from any of the 34 tenant tables, and a foreign insert is refused.
func TestIdentityTenantIsolation(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	if _, err := su.Exec(ctx, `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), $1, 'AAA', 'A team', 'a'), (gen_random_uuid(), $2, 'BBB', 'B team', 'a')`, wsA, wsB); err != nil {
		t.Fatal(err)
	}
	seeded := map[string]int{}
	for _, rel := range identityTenantTables {
		var n int
		if err := su.QueryRow(ctx, `SELECT count(*) FROM public.`+rel).Scan(&n); err != nil {
			t.Fatal(err)
		}
		seeded[rel] = n
	}
	for _, rel := range []string{"roles", "workspace_members", "teams"} {
		if seeded[rel] < 2 {
			t.Fatalf("seed of %s is %d rows", rel, seeded[rel])
		}
	}
	tx, done := ctxApp(e, t, wsA, uOwnA, false)
	for _, rel := range identityTenantTables {
		if n, _ := countOrDenied(t, tx, `SELECT count(*) FROM public.`+rel+` WHERE workspace_id = $1`, wsB); n != 0 {
			t.Errorf("context A reads %d rows of B in %s", n, rel)
		}
	}
	own := map[string]int{"roles": 3, "workspace_members": 3, "teams": 2}
	for rel, want := range own {
		if n := countIn(t, tx, `SELECT count(*) FROM public.`+rel); n != want {
			t.Errorf("context A reads %d rows of %s, want %d", n, rel, want)
		}
	}
	expectStates(t, tx, []idCase{
		ic("insert for B", "42501", `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), $1, 'CCC', 'x', 'a')`, wsB),
		ic("own insert", "", `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), $1, 'CCC', 'x', 'a')`, wsA),
		ic("update of B reaches no row", "", `UPDATE roles SET name = 'x' WHERE workspace_id = $1`, wsB),
		ic("move a row to B", "42501", `UPDATE teams SET workspace_id = $1`, wsB),
	})
	if rows, _ := try(tx, `DELETE FROM teams WHERE workspace_id = $1`, wsB); rows != 0 {
		t.Errorf("delete reached %d rows of B", rows)
	}
	done()
	for _, state := range []string{"", "empty"} {
		tx, done := inRole(e, t, "draqen_app", state)
		for _, rel := range append(append([]string{}, identityTenantTables...), "users", "workspaces", "auth_identities", "organizations") {
			if n, _ := countOrDenied(t, tx, `SELECT count(*) FROM public.`+rel); n != 0 {
				t.Errorf("state %q reads %d rows of %s", state, n, rel)
			}
		}
		done()
	}
	for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		tx, done := inRole(e, t, r, wsA.String())
		if _, st := try(tx, `SELECT count(*) FROM workspace_members`); st != "42501" {
			t.Errorf("%s reads workspace_members: %q", r, st)
		}
		done()
	}
}

// The global tables: users and auth identities are visible to their owner and to members of the context workspace, a workspace only when it is the
// context (or the user is a member), and the profile edit is limited to the acting user.
func TestIdentityGlobalTablePolicies(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `INSERT INTO auth_identities (id, user_id, provider, issuer, subject) VALUES (gen_random_uuid(), $1, 'local', 'draqen', 'a'), (gen_random_uuid(), $2, 'local', 'draqen', 'b')`, uOwnA, uOwnB); err != nil {
		t.Fatal(err)
	}
	tx, done := ctxApp(e, t, wsA, uOwnA, false)
	defer done()
	for q, want := range map[string]int{
		`SELECT count(*) FROM users`: 3, `SELECT count(*) FROM users WHERE id = '` + uOwnB.String() + `'`: 0, `SELECT count(*) FROM auth_identities`: 1,
		`SELECT count(*) FROM workspaces`: 1, `SELECT count(*) FROM workspaces WHERE id = '` + wsB.String() + `'`: 0,
	} {
		if n := countIn(t, tx, q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	for _, c := range []struct {
		name, sql string
		rows      int64
		state     string
		args      []any
	}{
		{"own profile", `UPDATE users SET name = 'New' WHERE id = $1`, 1, "", []any{uOwnA}},
		{"another member's profile", `UPDATE users SET name = 'New' WHERE id = $1`, 0, "", []any{uDevA}},
		{"instance admin mirror column", `UPDATE users SET is_instance_admin = true WHERE id = $1`, 0, "42501", []any{uOwnA}},
		{"user insert", `INSERT INTO users (id, email, name, claimed_at) VALUES (gen_random_uuid(), 'x@example.test', 'X', now())`, 0, "42501", nil},
		{"workspace rename", `UPDATE workspaces SET name = 'Renamed' WHERE id = $1`, 1, "", []any{wsA}},
		{"workspace status", `UPDATE workspaces SET status = 'deleted' WHERE id = $1`, 0, "42501", []any{wsA}},
		{"other workspace rename", `UPDATE workspaces SET name = 'Renamed' WHERE id = $1`, 0, "", []any{wsB}},
	} {
		if rows, st := try(tx, c.sql, c.args...); rows != c.rows || st != c.state {
			t.Errorf("%s: rows %d state %q, want %d %q", c.name, rows, st, c.rows, c.state)
		}
	}
}

// user_sessions: the restrictive policy limits a non-admin to their own sessions, app.is_admin = 1 lifts it inside the workspace only.
func TestIdentitySessionsRestrictivePolicy(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	su := e.conn(t, "postgres", "draqen")
	for _, u := range []uuid.UUID{uOwnA, uDevA} {
		if _, err := su.Exec(context.Background(), `INSERT INTO user_sessions (id, workspace_id, user_id, session_key) VALUES (gen_random_uuid(), $1, $2, convert_to(gen_random_uuid()::text, 'UTF8'))`, wsA, u); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		user  uuid.UUID
		admin bool
		want  int
	}{{uOwnA, false, 1}, {uDevA, false, 1}, {uOwnA, true, 2}, {uuid.Nil, false, 0}} {
		tx, done := ctxApp(e, t, wsA, c.user, c.admin)
		if n := countIn(t, tx, `SELECT count(*) FROM user_sessions`); n != c.want {
			t.Errorf("user %v admin %v sees %d sessions, want %d", c.user, c.admin, n, c.want)
		}
		done()
	}
	tx, done := ctxApp(e, t, wsB, uOwnA, true)
	defer done()
	if n := countIn(t, tx, `SELECT count(*) FROM user_sessions`); n != 0 {
		t.Errorf("an admin flag reads %d sessions of another workspace", n)
	}
}
