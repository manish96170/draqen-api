package authzcache

// SQL of the loader, named after the sqlc convention (db/queries/identity). The generator does not exist in this tree yet; the statements stay in
// one file so that they move to db/queries/identity/*.sql unchanged when it does.

// probeSQL is one statement, one snapshot: the roles epoch (subject nil row), the member epoch, workspaces.status and users.status. The two
// statuses have no epoch of their own, so they are read on every call and overlaid on cached snapshots.
const probeSQL = `-- name: Probe :one
SELECT w.status,
  coalesce((SELECT e.authz_epoch FROM authz_epochs e WHERE e.workspace_id = w.id AND e.subject_id = '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint,
  coalesce((SELECT e.authz_epoch FROM authz_epochs e WHERE e.workspace_id = w.id AND e.subject_id = $2::uuid AND $2::uuid <> '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint,
  coalesce((SELECT u.status FROM users u WHERE u.id = $2::uuid), '')
FROM workspaces w WHERE w.id = $1`

const (
	rolesSQL = `-- name: WorkspaceRoles :many
SELECT id, member_type, base_role_id, is_protected FROM roles WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY id`
	cellsSQL = `-- name: WorkspaceCells :many
SELECT p.id, p.role_id, p.permission, p.effect, p.condition, p.scope_type, p.scope_id, p.orphaned_at
FROM role_permissions p JOIN roles r ON r.workspace_id = p.workspace_id AND r.id = p.role_id AND r.deleted_at IS NULL
WHERE p.workspace_id = $1 ORDER BY p.role_id, p.id`
	teamsSQL = `-- name: WorkspaceTeams :many
SELECT t.id, c.ancestor_id FROM teams t
LEFT JOIN team_closure c ON c.workspace_id = t.workspace_id AND c.descendant_id = t.id AND c.ancestor_id <> t.id
WHERE t.workspace_id = $1 AND t.deleted_at IS NULL ORDER BY t.id, c.depth DESC`
)

const (
	memberSQL = `-- name: ActorMember :one
SELECT m.member_type, m.status, m.role_id, m.customer_id, m.organization_id, m.expires_at, (r.system_key = 'owner')
FROM workspace_members m JOIN roles r ON r.workspace_id = m.workspace_id AND r.id = m.role_id AND r.deleted_at IS NULL
WHERE m.workspace_id = $1 AND m.user_id = $2`
	groupsSQL = `-- name: ActorGroups :many
SELECT gm.group_id FROM group_members gm
JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id AND g.archived_at IS NULL
WHERE gm.workspace_id = $1 AND gm.user_id = $2 ORDER BY gm.group_id`
	assignmentsSQL = `-- name: ActorAssignments :many
SELECT a.id, a.role_id, a.scope_type, a.scope_id, a.access_level, a.source, a.expires_at, a.group_id
FROM role_assignments a JOIN roles r ON r.workspace_id = a.workspace_id AND r.id = a.role_id AND r.deleted_at IS NULL
WHERE a.workspace_id = $1 AND a.revoked_at IS NULL AND (a.expires_at IS NULL OR a.expires_at > $3)
 AND ((a.subject_type = 'user' AND a.user_id = $2) OR (a.subject_type = 'group' AND a.group_id IN (
   SELECT gm.group_id FROM group_members gm JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id AND g.archived_at IS NULL
   WHERE gm.workspace_id = $1 AND gm.user_id = $2)))
ORDER BY a.id`
)
