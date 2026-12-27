// kb:authoring

package article

const (
	sqlBumpVersion = `UPDATE kb_articles a SET version = a.version + 1 WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`
	sqlScopeLabels = `SELECT id, name FROM customers WHERE workspace_id = $1 AND id = ANY($2) AND deleted_at IS NULL AND merged_into_customer_id IS NULL UNION ALL SELECT id, name FROM customer_tiers WHERE workspace_id = $1 AND id = ANY($3)`
)
