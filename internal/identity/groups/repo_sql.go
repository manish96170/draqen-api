package groups

const groupCols = `g.id, g.workspace_id, g.name, g.description, g.external_id, g.member_type, g.source, g.customer_id, g.organization_id, lower(g.name),
  (SELECT count(*) FROM group_members gm WHERE gm.workspace_id = g.workspace_id AND gm.group_id = g.id)::int,
  g.archived_at, g.created_at, g.updated_at, g.version`

const (
	sqlGet        = `SELECT ` + groupCols + ` FROM groups g WHERE g.workspace_id = $1 AND g.id = $2`
	sqlLockShare  = sqlGet + ` FOR SHARE OF g`
	sqlLockUpdate = sqlGet + ` FOR UPDATE OF g`
	sqlList       = `SELECT ` + groupCols + ` FROM groups g WHERE g.workspace_id = $1
  AND ($2::text = '' OR g.member_type = $2)
  AND ($3::text = '' OR strpos(lower(g.name), lower($3)) > 0)
  AND ($4::boolean OR g.archived_at IS NULL)
  AND ($5::text IS NULL OR (lower(g.name), g.id) > ($5, $6::uuid))
ORDER BY lower(g.name), g.id LIMIT $7`
	sqlInsert = `INSERT INTO groups (id, workspace_id, name, description, member_type, source, customer_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	sqlUpdate = `UPDATE groups SET name = $4, description = $5, version = version + 1
WHERE workspace_id = $1 AND id = $2 AND version = $3 AND archived_at IS NULL`
	sqlArchive = `UPDATE groups SET archived_at = now(), version = version + 1 WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`
	sqlRevoke  = `UPDATE role_assignments SET revoked_at = now(), revoked_by_id = $3
WHERE workspace_id = $1 AND subject_type = 'group' AND group_id = $2 AND revoked_at IS NULL RETURNING id`
	sqlLiveAssigns   = `SELECT count(*) FROM role_assignments WHERE workspace_id = $1 AND subject_type = 'group' AND group_id = $2 AND revoked_at IS NULL`
	sqlDeleteMembers = `DELETE FROM group_members WHERE workspace_id = $1 AND group_id = $2 RETURNING user_id`
	sqlStates        = `SELECT m.user_id, m.member_type, m.status, m.organization_id FROM workspace_members m
WHERE m.workspace_id = $1 AND m.user_id = ANY($2::uuid[]) ORDER BY m.user_id FOR SHARE OF m`
	sqlAddMembers = `INSERT INTO group_members (workspace_id, group_id, user_id, member_type)
SELECT $1::uuid, $2::uuid, u, $3::text FROM unnest($4::uuid[]) AS u ON CONFLICT (group_id, user_id) DO NOTHING RETURNING user_id`
	sqlRemoveMember = `DELETE FROM group_members WHERE workspace_id = $1 AND group_id = $2 AND user_id = $3`
	sqlListMembers  = `SELECT m.user_id, m.member_type, m.source, m.created_at FROM group_members m
WHERE m.workspace_id = $1 AND m.group_id = $2 AND ($3::uuid IS NULL OR m.user_id > $3) ORDER BY m.user_id LIMIT $4`
)
