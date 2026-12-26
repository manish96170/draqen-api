// kb:authoring

package scopes

// The SQL of the audience scopes, shared by the article and the category services; every function runs in the caller's transaction.
const (
	sqlScopeListRows = `SELECT id, scope_type, scope_id FROM kb_audience_scopes WHERE workspace_id = $1 AND target_type = $2 AND target_id = $3 ORDER BY scope_type, scope_id`
	sqlScopeLiveCust = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2) AND deleted_at IS NULL AND merged_into_customer_id IS NULL`
	sqlScopeLiveTier = `SELECT id FROM customer_tiers WHERE workspace_id = $1 AND id = ANY($2) AND archived_at IS NULL`
	sqlScopeInsert   = `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES ($1, $2, $3, $4, $5, $6)`
	sqlScopeDelete   = `DELETE FROM kb_audience_scopes WHERE workspace_id = $1 AND id = ANY($2)`
)
