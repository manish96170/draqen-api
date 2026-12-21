// kb:authoring

package category

// SQL of the authoring store. Every statement names workspace_id; RLS isolates the workspace as well.

const catCols = `c.id, c.workspace_id, c.parent_id, c.translation_group_id, c.slug, c.language, c.name, c.description, c.icon, c.audience,
  c.sort_key, c.path, c.depth, c.article_count, c.version, c.archived_at, c.deleted_at, c.created_at, c.updated_at`

const (
	sqlDefaultLanguage = `SELECT coalesce((SELECT r.default_language FROM workspace_regional r WHERE r.workspace_id = $1), 'en')`
	sqlPeek            = `SELECT c.language FROM kb_categories c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL`
	sqlPeekAudience    = `SELECT c.audience FROM kb_categories c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL`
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
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden, 1 AS lvl
  FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = $2
  UNION ALL
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL), c.lvl + 1
  FROM kb_categories k JOIN chain c ON k.workspace_id = $1 AND k.id = c.parent_id WHERE c.lvl < 4)
SELECT id, audience, hidden FROM chain ORDER BY lvl DESC`

// One statement locks the whole affected set root to leaf (depth, id): the ancestors of the category and of the target parent ($2) and the
// subtree of the category ($3). Publishers lock their chain root to leaf too, so no two transactions wait for each other.
const sqlLockSet = `WITH RECURSIVE up AS (
  SELECT k.id, k.parent_id, 1 AS lvl FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = ANY($2::uuid[])
  UNION ALL
  SELECT k.id, k.parent_id, u.lvl + 1 FROM kb_categories k JOIN up u ON k.workspace_id = $1 AND k.id = u.parent_id WHERE u.lvl < 4),
down AS (
  SELECT k.id, 1 AS lvl FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = $3::uuid
  UNION ALL
  SELECT k.id, d.lvl + 1 FROM kb_categories k JOIN down d ON k.workspace_id = $1 AND k.parent_id = d.id WHERE d.lvl < 4)
SELECT c.id FROM kb_categories c WHERE c.workspace_id = $1 AND (c.id IN (SELECT id FROM up) OR c.id IN (SELECT id FROM down))
ORDER BY c.depth, c.id FOR UPDATE OF c`

const sqlDescendants = `SELECT ` + catCols + ` FROM kb_categories c
WHERE c.workspace_id = $1 AND c.language = $2 AND c.deleted_at IS NULL AND c.path LIKE $3 || '/%'
ORDER BY c.depth, c.path FOR UPDATE OF c`

// The chain nodes of the live descendants $3 below the category $2: each live descendant and its ancestors up to (not including) the
// category, deleted and archived ancestors included because they hide the rows below them (visibility rowOK). Deleted rows that have no
// live descendant are never touched, so repeated create/delete cycles cost nothing. Shallowest first.
const sqlSubtreeNodes = `WITH RECURSIVE up AS (
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden, k.depth, 1 AS lvl
  FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = ANY($3::uuid[])
  UNION ALL
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL), k.depth, u.lvl + 1
  FROM kb_categories k JOIN up u ON k.workspace_id = $1 AND k.id = u.parent_id WHERE u.id <> $2 AND u.lvl < 4)
SELECT DISTINCT id, parent_id, audience, hidden, depth FROM up WHERE id <> $2 ORDER BY depth, id`

const sqlCountLive = `SELECT count(*) FROM kb_categories c WHERE c.workspace_id = $1 AND c.language = $2 AND c.deleted_at IS NULL`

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
