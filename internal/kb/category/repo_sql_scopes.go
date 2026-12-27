// kb:authoring

package category

const sqlBumpVersion = `UPDATE kb_categories c SET version = c.version + 1 WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL RETURNING c.version`
