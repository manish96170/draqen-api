package customers

// SQL of the note and project-link stores. Every statement names workspace_id; RLS isolates the workspace as well.

const noteCols = `n.id, n.workspace_id, n.customer_id, n.author_id, n.body_json, n.body_text, n.is_pinned, n.edited_at, n.deleted_at, n.created_at, n.updated_at`

const (
	sqlNotesHead   = `SELECT ` + noteCols + ` FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.deleted_at IS NULL`
	sqlNotesTail   = ` ORDER BY n.is_pinned DESC, n.created_at DESC, n.id DESC LIMIT `
	sqlNotesFirst  = sqlNotesHead + sqlNotesTail + `$3`
	sqlNotesNext   = sqlNotesHead + ` AND (n.is_pinned, n.created_at, n.id) < ($3, $4, $5)` + sqlNotesTail + `$6`
	sqlNotesPos    = `SELECT n.is_pinned, n.created_at FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL`
	sqlNoteGet     = `SELECT ` + noteCols + ` FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL`
	sqlNoteGetLock = sqlNoteGet + ` FOR UPDATE OF n`
	sqlNoteIns     = `INSERT INTO customer_notes AS n (id, workspace_id, customer_id, author_id, body_json, body_text, is_pinned)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7) RETURNING ` + noteCols
	sqlNoteSave = `UPDATE customer_notes AS n SET body_json = $4::jsonb, body_text = $5, is_pinned = $6, edited_at = CASE WHEN $7 THEN now() ELSE n.edited_at END
WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL RETURNING ` + noteCols
	sqlNoteDel = `UPDATE customer_notes AS n SET deleted_at = now(), is_pinned = false
WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL RETURNING ` + noteCols
	sqlPinned   = `SELECT count(*) FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.is_pinned AND n.deleted_at IS NULL`
	sqlMentions = `SELECT count(DISTINCT m.user_id) FROM workspace_members m WHERE m.workspace_id = $1 AND m.user_id = ANY($2::uuid[]) AND m.member_type = 'internal' AND m.status = 'active'`
)

const (
	sqlLinkIns = `INSERT INTO customer_projects (id, workspace_id, customer_id, project_id, linked_by_id) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, customer_id, project_id) DO NOTHING RETURNING created_at`
	sqlLinkCount = `SELECT count(*) FROM customer_projects WHERE workspace_id = $1 AND customer_id = $2`
	sqlLinkDel   = `DELETE FROM customer_projects WHERE workspace_id = $1 AND customer_id = $2 AND project_id = $3 RETURNING 1`
)
