//go:build dbtest

package roles

import "testing"

func q(tag string) string { return wsA_(tag) }

const insU = `INSERT INTO users (id, kind, email, name, claimed_at, status) VALUES `

// F02-48 (3.2, 4.1): users.status transitions, immutable member types, the role base chain and the checks of the user, workspace and member rows.
func TestIdentityUserRoleMemberRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	runIdTries(t, su, []idTry{
		{"stub straight to suspended", insU + `('00000000-0000-0000-0000-0000000000e1', 'human', 's@example.test', 'S', NULL, 'stub')`, ""},
		{"stub to suspended is refused", `UPDATE users SET status = 'suspended' WHERE id = '00000000-0000-0000-0000-0000000000e1'`, "23514"},
		{"stub to active is a claim", `UPDATE users SET status = 'active', claimed_at = now() WHERE id = '00000000-0000-0000-0000-0000000000e1'`, ""},
		{"active to suspended and back", `UPDATE users SET status = 'suspended' WHERE id = '00000000-0000-0000-0000-0000000000e1'; UPDATE users SET status = 'active' WHERE id = '00000000-0000-0000-0000-0000000000e1'`, ""},
		{"active to stub is refused", `UPDATE users SET status = 'stub' WHERE id = '00000000-0000-0000-0000-0000000000e1'`, "23514"},
		{"email is unique", insU + `(gen_random_uuid(), 'human', 'S@EXAMPLE.TEST', 'S2', now(), 'active')`, "23505"},
		{"human without email", insU + `(gen_random_uuid(), 'human', NULL, 'X', now(), 'active')`, "23514"},
		{"app user with a status other than active or deactivated", insU + `(gen_random_uuid(), 'app', NULL, 'X', now(), 'suspended')`, "23514"},
		{"unclaimed active user", insU + `(gen_random_uuid(), 'human', 'u@example.test', 'X', NULL, 'active')`, "23514"},
		{"merged into itself", `UPDATE users SET merged_into_user_id = id WHERE id = ` + q("u1"), "23514"},
		{"workspace slug", `INSERT INTO workspaces (id, slug, name, security_policy) VALUES (gen_random_uuid(), 'Bad_Slug', 'x', '{}')`, "23514"},
		{"suspended workspace without a reason", `UPDATE workspaces SET status = 'suspended' WHERE id = '` + w + `'`, "23514"},
		{"suspended workspace with a reason", `UPDATE workspaces SET status = 'suspended', suspended_reason = 'billing' WHERE id = '` + w + `'; UPDATE workspaces SET status = 'active', suspended_reason = NULL WHERE id = '` + w + `'`, ""},
		{"security policy must be an object", `UPDATE workspaces SET security_policy = '[]' WHERE id = '` + w + `'`, "23514"},
		{"member type of a role is immutable", `UPDATE roles SET member_type = 'guest' WHERE id = ` + q("r_dev"), "23514"},
		{"member type of a member is immutable", `UPDATE workspace_members SET member_type = 'customer' WHERE workspace_id = '` + w + `' AND user_id = ` + q("u3"), "23514"},
		{"member type of a group is immutable", `UPDATE groups SET member_type = 'guest' WHERE id = ` + q("g1"), "23514"},
		{"customer role for an internal member", `UPDATE workspace_members SET role_id = ` + q("r_guest") + ` WHERE workspace_id = '` + w + `' AND user_id = ` + q("u3"), "23503"},
		{"owner role for a guest", `INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES (gen_random_uuid(), '` + w + `', 'owner', 'O2', 'guest', 'z')`, "23514"},
		{"second owner role", `INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES (gen_random_uuid(), '` + w + `', 'owner', 'O3', 'internal', 'z')`, "23505"},
		{"role names are unique per workspace, case blind", `INSERT INTO roles (id, workspace_id, name, member_type, sort_key) VALUES (gen_random_uuid(), '` + w + `', 'DEVELOPER', 'internal', 'z')`, "23505"},
		{"guest member without expiry", `INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), '` + w + `', ` + q("u9") + `, 'guest', ` + q("r_guest") + `)`, "23514"},
		{"customer id on an internal member", `UPDATE workspace_members SET customer_id = gen_random_uuid() WHERE workspace_id = '` + w + `' AND user_id = ` + q("u3"), "23514"},
		{"role base chain: three levels", `INSERT INTO roles (id, workspace_id, name, member_type, sort_key, base_role_id) VALUES (` + q("b1") + `, '` + w + `', 'b1', 'internal', 'z', ` + q("r_dev") + `), (` + q("b2") + `, '` + w + `', 'b2', 'internal', 'z', ` + q("b1") + `), (` + q("b3") + `, '` + w + `', 'b3', 'internal', 'z', ` + q("b2") + `)`, ""},
		{"role base chain: a fourth level", `INSERT INTO roles (id, workspace_id, name, member_type, sort_key, base_role_id) VALUES (gen_random_uuid(), '` + w + `', 'b4', 'internal', 'z', ` + q("b3") + `)`, "23514"},
		{"role base chain: a cycle", `UPDATE roles SET base_role_id = ` + q("b3") + ` WHERE id = ` + q("r_dev"), "23514"},
		{"role base chain of another member type", `INSERT INTO roles (id, workspace_id, name, member_type, sort_key, base_role_id) VALUES (gen_random_uuid(), '` + w + `', 'b5', 'guest', 'z', ` + q("r_dev") + `)`, "23503"},
		{"role cell scope without a target (checks only)", `SET LOCAL session_replication_role = replica; INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, scope_type) VALUES (gen_random_uuid(), '` + w + `', ` + q("r_dev") + `, 'issue.read', 'allow', 'team')`, "23514"},
		{"role cell workspace scope with a target (checks only)", `SET LOCAL session_replication_role = replica; INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, scope_type, scope_id) VALUES (gen_random_uuid(), '` + w + `', ` + q("r_dev") + `, 'issue.read', 'allow', 'workspace', gen_random_uuid())`, "23514"},
	})
}

// F02-48 (3.12 to 3.14): team keys and aliases, the tree, members and the closure.
func TestIdentityTeamRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	team := func(tag, key, parent, extra string) string {
		return `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id` + extra + `) VALUES (` + q(tag) + `, '` + w + `', '` + key + `', 'n', 'a', ` + parent + `)`
	}
	runIdTries(t, su, []idTry{
		{"key must be upper case", team("x1", "lower", "NULL", ""), "23514"},
		{"key is unique per workspace", team("x1", "ENG", "NULL", ""), "23505"},
		{"key equal to the alias of another team", team("x1", "OLD", "NULL", ""), "23505"},
		{"alias equal to the key of another team", `INSERT INTO team_key_aliases (id, workspace_id, team_id, key) VALUES (gen_random_uuid(), '` + w + `', ` + q("t1") + `, 'OPS')`, "23505"},
		{"a key change keeps the old key as an alias", `UPDATE teams SET key = 'ENG2' WHERE id = ` + q("t1"), ""},
		{"the old key is now an alias of the team", `SELECT 1/(SELECT count(*)::int FROM team_key_aliases WHERE team_id = ` + q("t1") + ` AND key = 'ENG')`, ""},
		{"re-taking an own alias removes the alias", `UPDATE teams SET key = 'ENG' WHERE id = ` + q("t1"), ""},
		{"the retaken alias is gone", `SELECT 1/(1 - (SELECT count(*)::int FROM team_key_aliases WHERE team_id = ` + q("t1") + ` AND key = 'ENG'))`, ""},
		{"another team cannot take an alias", `UPDATE teams SET key = 'ENG2' WHERE id = ` + q("t2"), "23505"},
		{"child team", team("c1", "C1", q("t2"), ""), ""},
		{"parent loop", `UPDATE teams SET parent_team_id = ` + q("c1") + ` WHERE id = ` + q("t2"), "23514"},
		{"private child needs a private parent: parent made private", `UPDATE teams SET is_private = true WHERE id = ` + q("t2"), ""},
		{"public child of a private parent", team("c2", "C2", q("t2"), ""), "23514"},
	})
	runIdTries(t, su, []idTry{
		{"private child (values)", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (` + q("d1") + `, '` + w + `', 'D1', 'n', 'a', ` + q("c1") + `, true)`, ""},
		{"level 3", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (` + q("d2") + `, '` + w + `', 'D2', 'n', 'a', ` + q("d1") + `, true)`, ""},
		{"level 4", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (` + q("d3") + `, '` + w + `', 'D3', 'n', 'a', ` + q("d2") + `, true)`, ""},
		{"level 5", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (` + q("d4") + `, '` + w + `', 'D4', 'n', 'a', ` + q("d3") + `, true)`, ""},
		{"level 6 is refused", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (gen_random_uuid(), '` + w + `', 'D5', 'n', 'a', ` + q("d4") + `, true)`, "23514"},
		{"child of an organisation team in another organisation", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, organization_id) VALUES (gen_random_uuid(), '` + w + `', 'O9', 'n', 'a', ` + q("t1") + `, ` + q("o2") + `)`, "23514"},
		{"customer cannot join a team", `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ('` + w + `', ` + q("t2") + `, ` + q("u2") + `)`, "23514"},
		{"archived team takes no member", `UPDATE teams SET archived_at = now() WHERE id = ` + q("t2"), ""},
		{"member of an archived team", `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ('` + w + `', ` + q("t2") + `, ` + q("u1") + `)`, "23514"},
		{"closure depth above 5", `INSERT INTO team_closure (workspace_id, ancestor_id, descendant_id, depth) VALUES ('` + w + `', ` + q("t1") + `, ` + q("t2") + `, 6)`, "23514"},
		{"hard purge of a team keeps its key reserved", `DELETE FROM issues WHERE team_id = ` + q("t1") + `; DELETE FROM team_members WHERE team_id = ` + q("t1") + `; DELETE FROM team_issue_types WHERE team_id = ` + q("t1") + `; DELETE FROM team_closure WHERE ancestor_id = ` + q("t1") + `; DELETE FROM api_key_teams WHERE team_id = ` + q("t1") + `; DELETE FROM invitation_teams WHERE team_id = ` + q("t1") + `; DELETE FROM organization_grants WHERE scope_id = ` + q("t1") + `; DELETE FROM role_assignments WHERE scope_id = ` + q("t1") + `; DELETE FROM teams WHERE id = ` + q("t1"), ""},
		{"the purged key is reserved", `SELECT 1/(SELECT count(*)::int FROM team_key_aliases WHERE key = 'ENG' AND reserved_only AND team_id IS NULL AND workspace_id = '` + w + `')`, ""},
		{"nobody takes the reserved key", team("z1", "ENG", "NULL", ""), "23505"},
	})
}
