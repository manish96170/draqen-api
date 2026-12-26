package teams

const teamCols = `t.id, t.workspace_id, t.key::text, t.name, t.description, t.icon, t.color, t.sort_key, t.is_private, t.parent_team_id, t.organization_id,
  t.key_locked_at, t.archived_at, t.deleted_at, t.created_by_id, t.created_at, t.updated_at, t.version`

const (
	sqlGet        = `SELECT ` + teamCols + ` FROM teams t WHERE t.workspace_id = $1 AND t.id = $2 AND t.deleted_at IS NULL`
	sqlLockWeak   = sqlGet + ` FOR NO KEY UPDATE`
	sqlLockStrong = sqlGet + ` FOR UPDATE`
	sqlLockShared = sqlGet + ` FOR SHARE`
	sqlMember     = `SELECT EXISTS (SELECT 1 FROM team_members m WHERE m.workspace_id = $1 AND m.user_id = $2 AND m.team_id = $3)`
	sqlNextSort   = `SELECT max(t.sort_key COLLATE "C") FROM teams t WHERE t.workspace_id = $1 AND t.parent_team_id IS NOT DISTINCT FROM $2 AND t.deleted_at IS NULL`
	sqlInsert     = `INSERT INTO teams (id, workspace_id, key, name, description, icon, color, sort_key, is_private, parent_team_id, organization_id, created_by_id)
VALUES ($1, $2, $3::text, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	sqlClosureSelf   = `INSERT INTO team_closure (workspace_id, ancestor_id, descendant_id, depth) VALUES ($1, $2, $2, 0)`
	sqlClosureParent = `INSERT INTO team_closure (workspace_id, ancestor_id, descendant_id, depth)
SELECT c.workspace_id, c.ancestor_id, $2, c.depth + 1 FROM team_closure c WHERE c.workspace_id = $1 AND c.descendant_id = $3`
	sqlAliasCount = `SELECT count(*) FROM team_key_aliases a WHERE a.workspace_id = $1 AND a.team_id = $2`
	sqlKeyKnown   = `SELECT EXISTS (SELECT 1 FROM teams t WHERE t.workspace_id = $1 AND t.key = $2::text)
  OR EXISTS (SELECT 1 FROM team_key_aliases a WHERE a.workspace_id = $1 AND a.key = $2::text)`
	sqlKeyLocked = `SELECT t.key_locked_at IS NOT NULL FROM teams t WHERE t.workspace_id = $1 AND t.id = $2 AND t.deleted_at IS NULL`
	sqlSetLocked = `UPDATE teams SET key_locked_at = now() WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL AND key_locked_at IS NULL`
)

// The two update statements differ only in the key column: an UPDATE that names a unique-index column takes FOR UPDATE on the row, which conflicts with
// the FOR KEY SHARE of every foreign key insert (issues, counters), so the statement without it serves every edit that keeps the key.
const (
	sqlUpdateHead = `UPDATE teams SET name = $4, description = $5, icon = $6, color = $7, version = version + 1`
	sqlUpdateTail = ` WHERE workspace_id = $1 AND id = $2 AND version = $3 AND deleted_at IS NULL `
	sqlUpdate     = sqlUpdateHead + sqlUpdateTail
	sqlUpdateKey  = sqlUpdateHead + `, key = $8::text` + sqlUpdateTail
)
