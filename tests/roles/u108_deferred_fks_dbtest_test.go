//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The four foreign keys of F00-U108 that the identity module adds (20261211050000_u108_deferred_fks): they exist, are validated, refuse orphans and, where composite, other workspaces.
func TestU108DeferredForeignKeys(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	for _, k := range [][3]string{
		{"integrations", "fk_integrations_team_id", "FOREIGN KEY (workspace_id, team_id) REFERENCES teams(workspace_id, id)"},
		{"user_integration_accounts", "fk_user_integration_accounts_user_id", "FOREIGN KEY (user_id) REFERENCES users(id)"},
		{"rules", "fk_rules_owner_id", "FOREIGN KEY (owner_id) REFERENCES users(id)"},
		{"rules", "fk_rules_run_as_role_id", "FOREIGN KEY (workspace_id, run_as_role_id) REFERENCES roles(workspace_id, id)"},
	} {
		if n := column(t, e, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND contype = 'f' AND convalidated`, k[0], k[1]); len(n) != 1 || n[0] != k[2] {
			t.Errorf("%s.%s: got %v, want validated %q", k[0], k[1], n, k[2])
		}
	}
	for _, k := range []struct {
		table, lead string
		plain       bool
	}{
		{"integrations", "workspace_id,team_id", false},
		{"user_integration_accounts", "user_id", true},
		{"rules", "owner_id", true},
		{"rules", "workspace_id,run_as_role_id", false},
	} {
		q := `SELECT i.indexrelid::regclass::text FROM pg_index i WHERE i.indrelid = $1::regclass AND i.indisvalid AND i.indislive AND (NOT $3 OR i.indpred IS NULL) AND (SELECT string_agg(a.attname::text, ',' ORDER BY k.ord) FROM unnest(i.indkey::int2[]) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum WHERE k.ord <= $4) = $2`
		if n := column(t, e, q, k.table, k.lead, k.plain, int32(strings.Count(k.lead, ",")+1)); len(n) == 0 {
			t.Errorf("%s: no valid index (non-partial: %v) leading with %s", k.table, k.plain, k.lead)
		}
	}
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	exec := func(q string, args ...any) error { _, err := su.Exec(ctx, q, args...); return err }
	rule := `INSERT INTO rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id, run_as_type, run_as_role_id) VALUES (` + idExpr + `, $1, $2, 'schedule', '{}', '\x00', 'a', $3, $4, $5)`
	intg := `INSERT INTO integrations (id, workspace_id, type, name, scope_type, team_id, auth_method) VALUES (` + idExpr + `, $1, 'slack', 'n', $2, $3, 'oauth')`
	var iA uuid.UUID
	if err := su.QueryRow(ctx, `INSERT INTO integrations (id, workspace_id, type, name, auth_method) VALUES (`+idExpr+`, $1, 'slack', 'ok', 'oauth') RETURNING id`, wsA).Scan(&iA); err != nil {
		t.Fatal(err)
	}
	acct := `INSERT INTO user_integration_accounts (id, workspace_id, user_id, integration_id, external_user_id) VALUES (` + idExpr + `, $1, $2, $3, $4)`
	uA, tA, rA := idOf(wsA, "u1"), idOf(wsA, "t1"), idOf(wsA, "r_dev")
	for _, c := range []struct {
		name  string
		sql   string
		args  []any
		state string
	}{
		{"integration of a team of the workspace", intg, []any{wsA, "team", tA}, ""},
		{"integration without a team", intg, []any{wsA, "workspace", nil}, ""},
		{"integration of an unknown team", intg, []any{wsA, "team", uuid.New()}, "23503"},
		{"integration of a team of another workspace", intg, []any{wsA, "team", idOf(wsB, "t1")}, "23503"},
		{"account of a user", acct, []any{wsA, uA, iA, "x1"}, ""},
		{"account of an unknown user", acct, []any{wsA, uuid.New(), iA, "x2"}, "23503"},
		{"rule of an owner", rule, []any{wsA, "r1", uA, "system", nil}, ""},
		{"rule of an unknown owner", rule, []any{wsA, "r2", uuid.New(), "system", nil}, "23503"},
		{"rule run as a role of the workspace", rule, []any{wsA, "r3", uA, "role", rA}, ""},
		{"rule run as an unknown role", rule, []any{wsA, "r4", uA, "role", uuid.New()}, "23503"},
		{"rule run as a role of another workspace", rule, []any{wsA, "r5", uA, "role", idOf(wsB, "r_dev")}, "23503"},
	} {
		expectRefused(t, c.name, exec(c.sql, c.args...), c.state)
	}
	expectRefused(t, "team of another workspace on update", exec(`UPDATE integrations SET scope_type = 'team', team_id = $1 WHERE id = $2`, idOf(wsB, "t1"), iA), "23503")
}
