//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

type idTry struct {
	name, sql string
	want      string // SQLSTATE, "" for success
}

// runTries executes the statements in order on the superuser connection (RLS off, triggers and keys on); a failed statement leaves nothing behind.
func runIdTries(t *testing.T, su *pgx.Conn, tries []idTry) {
	t.Helper()
	for _, c := range tries {
		_, err := su.Exec(context.Background(), c.sql)
		if got := sqlState(err); got != c.want {
			t.Errorf("%s: state %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

// the ids of workspace A in the fixture, as SQL
func wsA_(tag string) string { return "md5('" + wsA.String() + tag + "')::uuid" }

// F02-48 (3.17): the role_permissions triggers: atom validity, member type ceiling, scope applicability and protected atoms of the owner role.
func TestIdentityRolePermissionTriggers(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	ins := func(role, perm, effect, scope, sid string) string {
		return `INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, scope_type, scope_id) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + wsA_(role) + `, '` + perm + `', '` + effect + `', '` + scope + `', ` + sid + `)`
	}
	team := wsA_("t1")
	runIdTries(t, su, []idTry{
		{"unknown atom", ins("r_dev", "no.such.atom", "allow", "workspace", "NULL"), "23514"},
		{"instance atom is not grantable", ins("r_dev", "instance.console.access", "allow", "workspace", "NULL"), "23514"},
		{"baseline atom is not grantable", ins("r_dev", "me.profile.edit", "allow", "workspace", "NULL"), "23514"},
		{"transition atoms are refused", ins("r_dev", "workflow.transition.a.b", "allow", "workspace", "NULL"), "23514"},
		{"static atom for an internal role", ins("r_dev", "comment.create.internal", "allow", "workspace", "NULL"), ""},
		{"internal-only atom allowed for a guest role", ins("r_guest", "comment.create.internal", "allow", "workspace", "NULL"), "23514"},
		{"internal-only atom denied for a guest role", ins("r_guest", "comment.create.internal", "deny", "workspace", "NULL"), ""},
		{"shared atom for a guest role", ins("r_guest", "issue.read", "allow", "workspace", "NULL"), ""},
		{"pattern atom for an internal role", ins("r_dev", "field.severity.edit", "allow", "workspace", "NULL"), ""},
		{"wildcard pattern atom", ins("r_dev", "field.*.edit", "allow", "workspace", "NULL"), ""},
		{"pattern atom for a guest role", ins("r_guest", "field.severity.edit", "allow", "workspace", "NULL"), "23514"},
		{"scope the atom does not apply to", ins("r_dev", "role.manage", "allow", "project", wsA_("p1")), "23514"},
		{"team scope of a missing team", ins("r_dev", "role.manage", "allow", "team", "gen_random_uuid()"), "23503"},
		{"team scope of a team of the workspace", ins("r_dev", "role.manage", "allow", "team", team), ""},
		{"team scope of a team of another workspace", ins("r_dev", "role.manage", "allow", "team", "md5('"+wsB.String()+"t1')::uuid"), "23503"},
		{"protected atom denied to the owner role", ins("r_owner", "role.manage", "deny", "workspace", "NULL"), "23514"},
		{"protected atom allowed at team scope to the owner role", ins("r_owner", "role.manage", "allow", "team", team), ""},
		{"protected atom allow row of the owner role deleted", `DELETE FROM role_permissions WHERE id = ` + wsA_("rp1"), "23514"},
		{"protected atom row of the owner role re-pointed", `UPDATE role_permissions SET permission = 'issue.read' WHERE id = ` + wsA_("rp1"), "23514"},
		{"non-protected atom denied to the owner role", ins("r_owner", "issue.read", "deny", "workspace", "NULL"), ""},
		{"scoped copy of the same cell", ins("r_dev", "role.manage", "allow", "team", team), "23505"},
	})
}

// F02-48 (4.1): at least one active owner; the guard is deferred so an ownership transfer can add the new owner first.
func TestIdentityOwnerExistsGuard(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	const ws = "00000000-0000-0000-0000-00000000000c"
	if _, err := su.Exec(ctx, `INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('00000000-0000-0000-0000-0000000000c1', 'human', 'c1@example.test', 'C1', now()), ('00000000-0000-0000-0000-0000000000c2', 'human', 'c2@example.test', 'C2', now());
	  INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('`+ws+`', 'wc', 'C', '{}');
	  INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES ('00000000-0000-0000-0000-0000000000d1', '`+ws+`', 'owner', 'Owner', 'internal', 'a'), ('00000000-0000-0000-0000-0000000000d2', '`+ws+`', 'viewer', 'Viewer', 'internal', 'b');
	  INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), '`+ws+`', '00000000-0000-0000-0000-0000000000c1', 'internal', '00000000-0000-0000-0000-0000000000d1'),
	    (gen_random_uuid(), '`+ws+`', '00000000-0000-0000-0000-0000000000c2', 'internal', '00000000-0000-0000-0000-0000000000d2')`); err != nil {
		t.Fatal(err)
	}
	m := func(u string) string {
		return `workspace_id = '` + ws + `' AND user_id = '00000000-0000-0000-0000-0000000000c` + u + `'`
	}
	role := func(r string) string { return `'00000000-0000-0000-0000-0000000000d` + r + `'` }
	commit := func(stmts ...string) string {
		tx, err := su.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s); err != nil {
				_ = tx.Rollback(ctx)
				return "stmt:" + sqlState(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return sqlState(err)
		}
		return ""
	}
	for _, c := range []struct {
		name, want string
		stmts      []string
	}{
		{"suspend the last owner", "23514", []string{`UPDATE workspace_members SET status = 'suspended' WHERE ` + m("1")}},
		{"remove the last owner", "23514", []string{`DELETE FROM workspace_members WHERE ` + m("1")}},
		{"demote the last owner", "23514", []string{`UPDATE workspace_members SET role_id = ` + role("2") + ` WHERE ` + m("1")}},
		{"soft delete the owner role", "23514", []string{`UPDATE roles SET deleted_at = now() WHERE id = ` + role("1")}},
		{"edit the owner role", "", []string{`UPDATE roles SET description = 'd' WHERE id = ` + role("1")}},
		{"edit the owner member", "", []string{`UPDATE workspace_members SET title = 'CEO' WHERE ` + m("1")}},
		{"suspend a non-owner", "", []string{`UPDATE workspace_members SET status = 'suspended' WHERE ` + m("2")}},
		{"transfer: the new owner first, in one transaction", "", []string{`UPDATE workspace_members SET status = 'active', role_id = ` + role("1") + ` WHERE ` + m("2"), `UPDATE workspace_members SET role_id = ` + role("2") + ` WHERE ` + m("1")}},
		{"the new owner is now the last one", "23514", []string{`DELETE FROM workspace_members WHERE ` + m("2")}},
		{"a workspace in deletion needs no owner", "", []string{`UPDATE workspaces SET status = 'pending_deletion' WHERE id = '` + ws + `'`, `DELETE FROM workspace_members WHERE ` + m("2")}},
	} {
		if got := commit(c.stmts...); got != c.want {
			t.Errorf("%s: state %q, want %q", c.name, got, c.want)
		}
	}
}
