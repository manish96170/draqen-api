//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func idCountAs(t testing.TB, e *env, ws uuid.UUID, user any, admin bool, sql string) int {
	t.Helper()
	tx, done := idTx(e, t, ws, user, admin, false)
	defer done()
	var n int
	if err := tx.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// F02-48 (3.1, 3.2, 3.3, 3.7, 3.11): the policies that read membership, as the app role sees them.
func TestIdentityMembershipPolicies(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `INSERT INTO auth_identities (id, user_id, provider, issuer, subject) VALUES (gen_random_uuid(), $1, 'local', 'draqen', 'a'), (gen_random_uuid(), $2, 'local', 'draqen', 'b')`, idOf(wsA, "u1"), idOf(wsB, "u1")); err != nil {
		t.Fatal(err)
	}
	u1 := idOf(wsA, "u1")
	for _, c := range []struct {
		name, sql string
		ws        uuid.UUID
		user      any
		admin     bool
		want      int
	}{
		{"users of the workspace", `SELECT count(*) FROM users`, wsA, u1, false, 3},
		{"users with no user in the context", `SELECT count(*) FROM users`, wsA, nil, false, 3},
		{"a user of another workspace sees itself and the members", `SELECT count(*) FROM users`, wsA, idOf(wsB, "u1"), false, 4},
		{"workspaces", `SELECT count(*) FROM workspaces`, wsA, u1, false, 1},
		{"organisations linked to the workspace", `SELECT count(*) FROM organizations`, wsA, u1, false, 2},
		{"identities of members", `SELECT count(*) FROM auth_identities`, wsA, nil, false, 1},
		{"own sessions", `SELECT count(*) FROM user_sessions`, wsA, u1, false, 1},
		{"sessions of another member", `SELECT count(*) FROM user_sessions`, wsA, idOf(wsA, "u3"), false, 0},
		{"sessions as an administrator", `SELECT count(*) FROM user_sessions`, wsA, idOf(wsA, "u3"), true, 1},
	} {
		if got := idCountAs(t, e, c.ws, c.user, c.admin, c.sql); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	tx, done := idTx(e, t, wsA, u1, false, false)
	defer done()
	for _, c := range []struct {
		name, sql string
		args      []any
		rows      int64
		state     string
	}{
		{"own profile", `UPDATE users SET name = 'Me' WHERE id = $1`, []any{u1}, 1, ""},
		{"profile of a colleague", `UPDATE users SET name = 'X' WHERE id <> $1`, []any{u1}, 0, ""},
		{"status of the own user", `UPDATE users SET status = 'suspended' WHERE id = $1`, []any{u1}, 0, "42501"},
		{"new user", `INSERT INTO users (id, name) VALUES (gen_random_uuid(), 'x')`, nil, 0, "42501"},
		{"own workspace name", `UPDATE workspaces SET name = 'Renamed' WHERE id = $1`, []any{wsA}, 1, ""},
		{"workspace of another tenant", `UPDATE workspaces SET name = 'X' WHERE id <> $1`, []any{wsA}, 0, ""},
		{"workspace status", `UPDATE workspaces SET status = 'deleted' WHERE id = $1`, []any{wsA}, 0, "42501"},
		{"new workspace", `INSERT INTO workspaces (id, slug, name, security_policy) VALUES (gen_random_uuid(), 'x-y', 'n', '{}')`, nil, 0, "42501"},
		{"realm secret read", `SELECT secret_enc FROM auth_realms LIMIT 1`, nil, 0, "42501"},
		{"api key hash read", `SELECT key_hash FROM api_keys LIMIT 1`, nil, 0, "42501"},
		{"closed table", `SELECT count(*) FROM local_credentials`, nil, 0, "42501"},
		{"instance table", `SELECT count(*) FROM instance_admins`, nil, 0, "42501"},
	} {
		if rows, st := try(tx, c.sql, c.args...); rows != c.rows || st != c.state {
			t.Errorf("%s: rows %d state %q, want %d %q", c.name, rows, st, c.rows, c.state)
		}
	}
}

// A second migrate up applies nothing, and the identity files are expand files only.
func TestIdentityMigrationsAreIdempotentAndExpandOnly(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("second migrate up applied %d files", n)
	}
	got := column(t, e, `SELECT phase || ':' || count(*) FROM platform.schema_migrations WHERE module = 'identity' GROUP BY phase`)
	if len(got) != 1 || got[0] != "expand:17" {
		t.Errorf("identity migrations: %v, want 17 expand files", got)
	}
}
