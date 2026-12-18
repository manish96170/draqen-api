// kb:authoring

package category

// SQL of the authoring store. Every statement names workspace_id; RLS isolates the workspace as well.

const catCols = `c.id, c.workspace_id, c.parent_id, c.translation_group_id, c.slug, c.language, c.name, c.description, c.icon, c.audience,
  c.sort_key, c.path, c.depth, c.article_count, c.version, c.archived_at, c.deleted_at, c.created_at, c.updated_at`

const (
	sqlDefaultLanguage = `SELECT coalesce((SELECT r.default_language FROM workspace_regional r WHERE r.workspace_id = $1), 'en')`
	sqlPeek            = `SELECT c.language FROM kb_categories c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL`
	sqlLock            = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlGetLock         = `SELECT ` + catCols + ` FROM kb_categories c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL FOR UPDATE OF c`
)

// $3 holds the exact candidate paths the suffix helper can produce; $4 is the category that is being written (its own row never counts).
const sqlPathsAmong = `SELECT c.path FROM kb_categories c
WHERE c.workspace_id = $1 AND c.language = $2 AND c.deleted_at IS NULL AND c.id <> $4 AND c.path = ANY($3::text[])`

const sqlArticleSlug = `SELECT EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id = $1 AND a.language = $2 AND a.category_id = $3
  AND a.deleted_at IS NULL AND lower(a.slug) = lower($4))`

const sqlWider = `SELECT count(*) FROM kb_articles a WHERE a.workspace_id = $1 AND a.category_id = $2 AND a.deleted_at IS NULL
  AND a.status = 'published' AND a.audience = ANY($3::text[])`

const sqlDropTarget = `DELETE FROM kb_slug_redirects r WHERE r.workspace_id = $1 AND r.target_type = 'category' AND r.target_id = $2`

const sqlTier = `SELECT cu.tier_id FROM customers cu WHERE cu.workspace_id = $1 AND cu.id = $2`

const sqlAncestors = `WITH RECURSIVE chain AS (
  SELECT k.id, k.parent_id, k.audience, 1 AS lvl FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = $2
  UNION ALL
  SELECT k.id, k.parent_id, k.audience, c.lvl + 1 FROM kb_categories k JOIN chain c ON k.workspace_id = $1 AND k.id = c.parent_id WHERE c.lvl < 4)
SELECT id, audience FROM chain ORDER BY lvl DESC`

const sqlScopedAmong = `SELECT DISTINCT s.target_id FROM kb_audience_scopes s WHERE s.workspace_id = $1 AND s.target_type = 'category' AND s.target_id = ANY($2::uuid[])`

// Customers that may read a category chain: every live customer that passes the scopes of each scoped customers category on it (RULE-3).
// $2 lists only categories that have scopes; $3 is the limit (one more than the cap, so an overflow is detected, never truncated).
const sqlCustomers = `SELECT cu.id FROM customers cu WHERE cu.workspace_id = $1 AND cu.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM unnest($2::uuid[]) AS sc(id) WHERE NOT EXISTS (
    SELECT 1 FROM kb_audience_scopes s WHERE s.workspace_id = $1 AND s.target_type = 'category' AND s.target_id = sc.id
      AND ((s.scope_type = 'customer' AND s.scope_id = cu.id) OR (s.scope_type = 'tier' AND s.scope_id = cu.tier_id))))
ORDER BY cu.id LIMIT $3`

const sqlDescendants = `SELECT ` + catCols + ` FROM kb_categories c
WHERE c.workspace_id = $1 AND c.language = $2 AND c.deleted_at IS NULL AND c.path LIKE $3 || '/%'
ORDER BY c.depth, c.path FOR UPDATE OF c`

const sqlSiblings = `SELECT c.id, c.sort_key FROM kb_categories c
WHERE c.workspace_id = $1 AND c.language = $2 AND c.deleted_at IS NULL AND c.id <> $4
  AND c.parent_id IS NOT DISTINCT FROM $3::uuid ORDER BY c.sort_key, c.id`

const sqlInsert = `INSERT INTO kb_categories AS c (id, workspace_id, parent_id, translation_group_id, slug, language, name, description, icon, audience,
  sort_key, path, depth)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (workspace_id, language, path) WHERE deleted_at IS NULL DO NOTHING RETURNING ` + catCols

const sqlUpdate = `UPDATE kb_categories c SET parent_id = $3, slug = $4, name = $5, description = $6, icon = $7, audience = $8, sort_key = $9,
  path = $10, depth = $11, version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL RETURNING ` + catCols

const sqlRewrite = `UPDATE kb_categories c SET path = v.path, depth = v.depth, version = c.version + 1
FROM unnest($2::uuid[], $3::text[], $4::int[]) AS v(id, path, depth)
WHERE c.workspace_id = $1 AND c.id = v.id RETURNING c.id, c.version`

const sqlRedirectUpsert = `INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id)
SELECT $1, $2, v.old_path, 'category', v.id FROM unnest($3::text[], $4::uuid[]) AS v(old_path, id)
WHERE NOT EXISTS (SELECT 1 FROM kb_categories k WHERE k.workspace_id = $1 AND k.language = $2 AND k.path = v.old_path AND k.deleted_at IS NULL)
ON CONFLICT (workspace_id, language, old_path) DO UPDATE SET target_type = 'category', target_id = excluded.target_id, created_at = now()`

const sqlRedirectDrop = `DELETE FROM kb_slug_redirects r WHERE r.workspace_id = $1 AND r.language = $2 AND r.old_path = ANY($3::text[])`

const sqlEmpty = `SELECT EXISTS (SELECT 1 FROM kb_categories k WHERE k.workspace_id = $1 AND k.parent_id = $2 AND k.deleted_at IS NULL),
  EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id = $1 AND a.category_id = $2 AND a.deleted_at IS NULL)`

const sqlSoftDelete = `UPDATE kb_categories c SET deleted_at = $3, version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL RETURNING c.version`
