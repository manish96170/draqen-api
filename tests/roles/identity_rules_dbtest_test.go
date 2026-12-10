//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// suTx is a rolled back superuser transaction on the seeded graph: the triggers and checks fire, RLS does not.
func suTx(e *env, t testing.TB) (pgx.Tx, func()) {
	t.Helper()
	tx, err := e.conn(t, "postgres", "draqen").Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tx, func() { _ = tx.Rollback(context.Background()) }
}

const insAtom = `INSERT INTO permission_atoms (atom, kind, pattern_regex, is_baseline, is_instance, allowed_member_types, applicable_scopes, is_protected, since_version) VALUES
 ('issue.update', 'static', NULL, false, false, '{internal}', '{workspace,team}', false, '1'),
 ('issue.read', 'static', NULL, false, false, '{internal,customer}', '{workspace,team,project}', false, '1'),
 ('role.manage', 'static', NULL, false, false, '{internal}', '{workspace}', true, '1'),
 ('me.profile.edit', 'static', NULL, true, false, '{internal,customer,guest}', '{workspace}', false, '1'),
 ('instance.console.access', 'static', NULL, false, true, '{internal}', '{workspace}', false, '1'),
 ('field.<key>.edit', 'pattern', '^field\.([a-z][a-z0-9_]{0,62}|\*)\.edit$', false, false, '{internal}', '{workspace,issue_type}', false, '1')`

const insRP = `INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, scope_type, scope_id) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6)`

// F02-48: users, roles and role_permissions rules.
func TestIdentityRolesAndPermissionsRules(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	tx, done := suTx(e, t)
	defer done()
	ctx := context.Background()
	if _, err := tx.Exec(ctx, insAtom); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET status = 'deactivated' WHERE id = $1`, uCusA); err != nil {
		t.Fatal(err)
	}
	team := uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ($1, $2, 'ENG', 'Eng', 'a')`, team, wsA); err != nil {
		t.Fatal(err)
	}
	u := func(name, state, sql string, args ...any) idCase { return ic(name, state, sql, args...) }
	expectStates(t, tx, []idCase{
		u("email in upper case", "23514", `INSERT INTO users (id, email, name, claimed_at) VALUES (gen_random_uuid(), 'X@Example.test', 'X', now())`),
		u("email is required for humans", "23514", `INSERT INTO users (id, name, claimed_at) VALUES (gen_random_uuid(), 'X', now())`),
		u("a placeholder needs no email", "", `INSERT INTO users (id, name, status) VALUES (gen_random_uuid(), 'P', 'placeholder')`),
		u("active without claim", "23514", `INSERT INTO users (id, email, name) VALUES (gen_random_uuid(), 'n@example.test', 'N')`),
		u("duplicate email", "23505", `INSERT INTO users (id, email, name, claimed_at) VALUES (gen_random_uuid(), 'oa@example.test', 'N', now())`),
		u("suspend", "", `UPDATE users SET status = 'suspended' WHERE id = $1`, uDevA),
		u("deactivated users do not become suspended", "23514", `UPDATE users SET status = 'suspended' WHERE id = $1`, uCusA),
		u("workspace slug", "23514", `INSERT INTO workspaces (id, slug, name) VALUES (gen_random_uuid(), 'Bad Slug', 'x')`),
		u("suspension needs a reason", "23514", `UPDATE workspaces SET status = 'suspended' WHERE id = $1`, wsA),
		u("suspension with a reason", "", `UPDATE workspaces SET status = 'suspended', suspended_reason = 'billing' WHERE id = $1`, wsA),
		u("owner role is internal", "23514", `INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES (gen_random_uuid(), $1, 'admin', 'Adm', 'customer', 'z')`, wsA),
		u("one system key per workspace", "23505", `INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES (gen_random_uuid(), $1, 'owner', 'Own2', 'internal', 'z')`, wsA),
		u("role names are unique ignoring case", "23505", insRole, uuid.New(), wsA, "DEVELOPER", nil),
		u("member type is immutable", "23514", `UPDATE roles SET member_type = 'guest' WHERE id = $1`, rDevA),
		u("base role of another type", "23503", insRole+"", uuid.New(), wsA, "Over customer", rCusA),
		u("protected role is not deleted", "23514", `DELETE FROM roles WHERE id = $1`, rOwnA),
		u("unknown atom", "23514", insRP, wsA, rDevA, "no.such", "allow", "workspace", nil),
		u("instance atom", "23514", insRP, wsA, rDevA, "instance.console.access", "allow", "workspace", nil),
		u("baseline atom", "23514", insRP, wsA, rDevA, "me.profile.edit", "allow", "workspace", nil),
		u("internal atom for a customer role", "23514", insRP, wsA, rCusA, "issue.update", "allow", "workspace", nil),
		u("a deny is always accepted", "", insRP, wsA, rCusA, "issue.update", "deny", "workspace", nil),
		u("customer atom for a customer role", "", insRP, wsA, rCusA, "issue.read", "allow", "workspace", nil),
		u("pattern atom", "", insRP, wsA, rDevA, "field.severity.edit", "allow", "workspace", nil),
		u("wildcard pattern atom", "", insRP, wsA, rDevA, "field.*.edit", "allow", "workspace", nil),
		u("pattern ceiling", "23514", insRP, wsA, rCusA, "field.severity.edit", "allow", "workspace", nil),
		u("transition atoms are not stored", "23514", insRP, wsA, rDevA, "workflow.transition.a.b", "allow", "workspace", nil),
		u("scope that the atom does not know", "23514", insRP, wsA, rDevA, "issue.update", "allow", "project", uuid.New()),
		u("missing team fails closed", "23503", insRP, wsA, rDevA, "issue.update", "allow", "team", uuid.New()),
		u("existing team", "", insRP, wsA, rDevA, "issue.update", "allow", "team", team),
		u("project target needs the project module", "23503", insRP, wsA, rDevA, "issue.read", "allow", "project", uuid.New()),
		u("team scope without id", "23514", insRP, wsA, rDevA, "issue.update", "allow", "team", nil),
		u("cell is unique", "23505", `WITH x AS (`+insRP+` RETURNING 1) `+insRP, wsA, rDevA, "issue.update", "allow", "workspace", nil),
		u("owner cannot be denied a protected atom", "23514", insRP, wsA, rOwnA, "role.manage", "deny", "workspace", nil),
		u("owner keeps a protected atom", "", insRP, wsA, rOwnA, "role.manage", "allow", "workspace", nil),
	})
}

const insRole = `INSERT INTO roles (id, workspace_id, system_key, name, member_type, base_role_id, sort_key) VALUES ($1, $2, NULL, $3, 'internal', $4, 'z')`

// F02-48: the base role chain (three bases at most, no cycle) and the protected cells of the owner role.
func TestIdentityRoleChainAndProtectedCells(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	tx, done := suTx(e, t)
	defer done()
	ctx := context.Background()
	if _, err := tx.Exec(ctx, insAtom); err != nil {
		t.Fatal(err)
	}
	u := func(name, state, sql string, args ...any) idCase { return ic(name, state, sql, args...) }
	r1, r2, r3, r4, r5 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{r1, r2, r3, r4} {
		var base any
		if i > 0 {
			base = []uuid.UUID{r1, r2, r3}[i-1]
		}
		if _, err := tx.Exec(ctx, insRole, id, wsA, "c"+fmt.Sprint(i), base); err != nil {
			t.Fatalf("chain %d: %v", i, err)
		}
	}
	expectStates(t, tx, []idCase{
		ic("a fifth role in the chain", "23514", insRole, r5, wsA, "c5", r4),
		ic("cycle", "23514", `UPDATE roles SET base_role_id = $1 WHERE id = $2`, r4, r1),
	})
	if _, err := tx.Exec(ctx, insRP, wsA, rOwnA, "role.manage", "allow", "workspace", nil); err != nil {
		t.Fatal(err)
	}
	expectStates(t, tx, []idCase{
		u("protected cell is not deleted", "23514", `DELETE FROM role_permissions WHERE role_id = $1 AND permission = 'role.manage'`, rOwnA),
		u("protected cell is not turned into a deny", "23514", `UPDATE role_permissions SET effect = 'deny' WHERE role_id = $1 AND permission = 'role.manage'`, rOwnA),
	})
}
