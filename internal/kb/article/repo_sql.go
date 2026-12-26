// kb:authoring

package article

// SQL of the authoring store. Every statement names workspace_id; RLS isolates the workspace as well.

// headCols is the head of an article with the path of its category; the reader and the writers scan it with scanHead.
const headCols = `a.id, a.workspace_id, a.category_id, a.translation_group_id, a.language, a.slug, a.audience, a.status, a.title, a.summary, a.tags,
  a.version, a.published_at, a.deleted_at, a.created_at, a.updated_at, a.archived_at, a.created_by_id, a.owner_id, a.review_due_at,
  a.scheduled_publish_at, a.is_machine_translated_draft, a.view_count, a.helpful_yes, a.helpful_no, a.etag, a.published_version_id,
  a.draft_version_id, a.body_json, coalesce(a.body_text, ''), coalesce(c.path, '')`

const headFrom = ` FROM kb_articles a LEFT JOIN kb_categories c ON c.workspace_id = a.workspace_id AND c.id = a.category_id`

const draftCols = `d.id, d.article_id, d.workspace_id, d.version_no, d.state, d.review_state, d.review_comment, d.reviewer_id, d.author_id,
  d.change_note, d.title, d.summary, d.body_json, d.body_text, d.category_id, d.audience, d.machine_translated, d.reviewed_human, d.created_at,
  (d.review_hash IS NOT NULL AND d.review_hash = md5(d.body_json::text || d.title || coalesce(d.summary, '')))`

const (
	sqlDefaultLanguage = `SELECT coalesce((SELECT r.default_language FROM workspace_regional r WHERE r.workspace_id = $1), 'en')`
	sqlTier            = `SELECT cu.tier_id FROM customers cu WHERE cu.workspace_id = $1 AND cu.id = $2`
	sqlLock            = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlPeek            = `SELECT a.category_id, a.language, a.audience FROM kb_articles a WHERE a.workspace_id = $1 AND a.id = $2`
	sqlGetLock         = `SELECT ` + headCols + headFrom + ` WHERE a.workspace_id = $1 AND a.id = $2 FOR UPDATE OF a`
	sqlDraft           = `SELECT ` + draftCols + ` FROM kb_article_versions d WHERE d.workspace_id = $1 AND d.id = $2`
)

// One statement share-locks the ancestors of the categories ($2) root to leaf (depth, id): the order the category writers of KB-05 take
// FOR UPDATE in, so an article transaction and a category writer never wait for each other in opposite order.
const sqlLockChain = `WITH RECURSIVE up AS (
  SELECT k.id, k.parent_id, 1 AS lvl FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = ANY($2::uuid[])
  UNION ALL
  SELECT k.id, k.parent_id, u.lvl + 1 FROM kb_categories k JOIN up u ON k.workspace_id = $1 AND k.id = u.parent_id WHERE u.lvl < 4)
SELECT c.id FROM kb_categories c WHERE c.workspace_id = $1 AND c.id IN (SELECT id FROM up) ORDER BY c.depth, c.id FOR SHARE OF c`

const sqlChain = `WITH RECURSIVE chain AS (
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden, k.deleted_at IS NOT NULL AS deleted,
    k.path, k.language, 1 AS lvl
  FROM kb_categories k WHERE k.workspace_id = $1 AND k.id = $2
  UNION ALL
  SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL), k.deleted_at IS NOT NULL, k.path, k.language, c.lvl + 1
  FROM kb_categories k JOIN chain c ON k.workspace_id = $1 AND k.id = c.parent_id WHERE c.lvl < 4)
SELECT id, audience, hidden, deleted, path, language FROM chain ORDER BY lvl DESC`

// $3: the candidate slugs; $4: the article that is being written (its own row never counts); $5: the parent category of a category that may
// collide with the article URL (RULE-14), NULL for an uncategorised article (root categories).
const sqlSlugsTaken = `SELECT lower(a.slug) FROM kb_articles a
WHERE a.workspace_id = $1 AND a.language = $2 AND a.deleted_at IS NULL AND a.id <> $4 AND lower(a.slug) = ANY($3::text[])
UNION
SELECT lower(k.slug) FROM kb_categories k
WHERE k.workspace_id = $1 AND k.language = $2 AND k.deleted_at IS NULL AND k.parent_id IS NOT DISTINCT FROM $5::uuid AND lower(k.slug) = ANY($3::text[])`

const (
	sqlGroupState = `SELECT EXISTS (SELECT 1 FROM kb_translation_groups g WHERE g.workspace_id = $1 AND g.id = $2 AND g.kind = 'article'),
  EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id = $1 AND a.translation_group_id = $2 AND a.language = $3 AND a.deleted_at IS NULL)`
	sqlInsertGroup = `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES ($1, $2, $3, 'article')`
)

const sqlInsertHead = `INSERT INTO kb_articles AS a (id, workspace_id, created_by_type, created_by_id, category_id, translation_group_id, language, slug, audience,
  status, title, summary, body_json, body_text, tags, search_config, draft_version_id, owner_id, etag)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'draft', $10, $11, $12::jsonb, $13, $14, $15::regconfig, $16, $17, $18)
ON CONFLICT DO NOTHING RETURNING a.id`

// version_no is the next one of the article; the caller holds the article row (new, or locked FOR UPDATE).
const sqlInsertVersion = `INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, summary, body_json, body_text, category_id,
  audience, author_id, change_note, machine_translated, reviewed_human)
SELECT $1, $2, $3, coalesce((SELECT max(v.version_no) FROM kb_article_versions v WHERE v.workspace_id = $2 AND v.article_id = $3), 0) + 1,
  'draft', $4, $5, $6::jsonb, $7, $8, $9, $10, $11, $12, $13`

const sqlSetDraft = `UPDATE kb_articles a SET draft_version_id = $3 WHERE a.workspace_id = $1 AND a.id = $2`

const sqlUpdateHead = `UPDATE kb_articles a SET category_id = $3, audience = $4, slug = $5, title = $6, summary = $7, tags = $8, owner_id = $9,
  review_due_at = $10, body_json = $11::jsonb, body_text = $12, etag = $13, status = $14, version = a.version + 1
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

const sqlUpdateDraft = `UPDATE kb_article_versions d SET title = $3, summary = $4, body_json = $5::jsonb, body_text = $6, category_id = $7, audience = $8,
  author_id = $9, review_state = CASE WHEN $10 THEN NULL ELSE d.review_state END, state = CASE WHEN $10 THEN 'draft' ELSE d.state END
WHERE d.workspace_id = $1 AND d.id = $2`

const sqlSoftDelete = `UPDATE kb_articles a SET deleted_at = $3, status = CASE WHEN a.status = 'archived' THEN 'archived' ELSE 'draft' END,
  scheduled_publish_at = NULL, scheduled_by_id = NULL, publish_attempts = 0, publish_first_due_at = NULL, version = a.version + 1
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

const sqlUndelete = `UPDATE kb_articles a SET deleted_at = NULL, slug = $3, version = a.version + 1
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NOT NULL RETURNING a.version`

const sqlRedirectDrop = `DELETE FROM kb_slug_redirects r WHERE r.workspace_id = $1 AND r.language = $2 AND r.old_path = ANY($3::text[])`

// A redirect is skipped when its old path is live (a live path resolves first, B83): a live category path or a live article path.
const sqlRedirectUpsert = `INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id)
SELECT $1, $2, $3, 'article', $4
WHERE NOT EXISTS (SELECT 1 FROM kb_categories k WHERE k.workspace_id = $1 AND k.language = $2 AND k.path = $3 AND k.deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM kb_articles a LEFT JOIN kb_categories c ON c.workspace_id = a.workspace_id AND c.id = a.category_id
    WHERE a.workspace_id = $1 AND a.language = $2 AND a.deleted_at IS NULL AND coalesce(c.path || '/', '') || a.slug = $3)
ON CONFLICT (workspace_id, language, old_path) DO UPDATE SET target_type = 'article', target_id = excluded.target_id, created_at = now()`

// List filters (the reader builds the WHERE from them; $-placeholders are bound by the builder).
const (
	sqlDraftJoin    = ` LEFT JOIN kb_article_versions d ON d.workspace_id = a.workspace_id AND d.id = a.draft_version_id`
	sqlNoSibling    = `NOT EXISTS (SELECT 1 FROM kb_articles t WHERE t.workspace_id = a.workspace_id AND t.translation_group_id = a.translation_group_id AND t.deleted_at IS NULL AND t.language = `
	sqlStaleSource  = `EXISTS (SELECT 1 FROM kb_articles s WHERE s.workspace_id = a.workspace_id AND s.id = a.source_article_id AND s.published_version_id IS NOT NULL AND s.published_version_id IS DISTINCT FROM (SELECT v.source_version_id FROM kb_article_versions v WHERE v.workspace_id = a.workspace_id AND v.id = coalesce(a.draft_version_id, a.published_version_id)))`
	sqlSiblingsFrom = ` FROM kb_articles a LEFT JOIN kb_categories c ON c.workspace_id = a.workspace_id AND c.id = a.category_id WHERE a.workspace_id = `
	sqlSummaryCols  = `a.id, a.workspace_id, a.title, a.summary, a.slug, coalesce(c.path, ''), a.language, a.audience, a.status, a.category_id, a.tags, a.published_at, a.updated_at, a.version, a.owner_id, a.review_due_at, a.view_count, a.helpful_yes, a.helpful_no`
	sqlSummaryFrom  = ` FROM kb_articles a LEFT JOIN kb_categories c ON c.workspace_id = a.workspace_id AND c.id = a.category_id`
)
