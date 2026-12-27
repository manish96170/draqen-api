// kb:authoring

package scopes

// The SQL of the audience scopes, shared by the article and the category services; every function runs in the caller's transaction.
const (
	sqlScopeListRows = `SELECT id, scope_type, scope_id FROM kb_audience_scopes WHERE workspace_id = $1 AND target_type = $2 AND target_id = $3 ORDER BY scope_type, scope_id`
	sqlScopeLiveCust = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2) AND deleted_at IS NULL AND merged_into_customer_id IS NULL`
	sqlScopeLiveTier = `SELECT id FROM customer_tiers WHERE workspace_id = $1 AND id = ANY($2) AND archived_at IS NULL`
	sqlScopeInsert   = `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES ($1, $2, $3, $4, $5, $6)`
	sqlScopeDelete   = `DELETE FROM kb_audience_scopes WHERE workspace_id = $1 AND id IN (SELECT id FROM kb_audience_scopes WHERE workspace_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE)`
	sqlScopeLabels   = `SELECT 'customer', id, name FROM customers WHERE workspace_id = $1 AND id = ANY($2) AND deleted_at IS NULL AND merged_into_customer_id IS NULL
UNION ALL SELECT 'tier', id, name FROM customer_tiers WHERE workspace_id = $1 AND id = ANY($3)`
)

// The rewrite of customer.merged. Rows of the source customer are locked FOR UPDATE in id order, a page at a time, then the target rows of the same
// targets in id order, so a concurrent writer that removes a target row commits before the decision is made (otherwise the source row would be
// dropped as a duplicate of a row that is then gone, and the target would lose its scope: fail open).
const (
	sqlMergePage = `SELECT id, target_id FROM kb_audience_scopes
WHERE workspace_id = $1 AND scope_type = 'customer' AND scope_id = $2 AND id > $3 ORDER BY id LIMIT $4 FOR UPDATE`
	sqlMergeLock = `SELECT id FROM kb_audience_scopes
WHERE workspace_id = $1 AND scope_type = 'customer' AND scope_id = $2 AND target_id = ANY($3) ORDER BY id FOR UPDATE`
	sqlMergeDrop = `DELETE FROM kb_audience_scopes s WHERE s.workspace_id = $1 AND s.id = ANY($2) AND s.scope_type = 'customer' AND s.scope_id = $3
  AND EXISTS (SELECT 1 FROM kb_audience_scopes t WHERE t.workspace_id = s.workspace_id AND t.target_type = s.target_type AND t.target_id = s.target_id
    AND t.scope_type = 'customer' AND t.scope_id = $4)`
	sqlMergeMove = `UPDATE kb_audience_scopes s SET scope_id = $4 WHERE s.workspace_id = $1 AND s.id = ANY($2) AND s.scope_type = 'customer' AND s.scope_id = $3`
)

// The chain of customers from $2 along merged_into_customer_id, at most 8 hops (a longer chain or a cycle never ends in a customer with a null
// merged_into_customer_id, which the caller reads as "unresolved").
const sqlMergeChain = `WITH RECURSIVE ch AS (
  SELECT c.id, c.merged_into_customer_id AS next, c.deleted_at IS NOT NULL AS gone, 0 AS hop FROM customers c WHERE c.workspace_id = $1 AND c.id = $2
  UNION ALL
  SELECT c.id, c.merged_into_customer_id, c.deleted_at IS NOT NULL, ch.hop + 1 FROM customers c JOIN ch ON c.workspace_id = $1 AND c.id = ch.next WHERE ch.hop < 8)
SELECT id, next, gone FROM ch ORDER BY hop`

// The source customer row is locked FOR SHARE first: the merge undo (an UPDATE of that row) waits for the rewrite, or the rewrite sees "not merged".
const (
	sqlMergeLockSource = `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR SHARE`
	sqlMergeAny        = `SELECT EXISTS (SELECT 1 FROM kb_audience_scopes WHERE workspace_id = $1 AND scope_type = 'customer' AND scope_id = $2)`
)
