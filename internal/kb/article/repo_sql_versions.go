// kb:authoring

package article

// SQL of the version reads. Every statement names workspace_id and article_id; ix_kb_article_versions_history serves the list.

const versionCols = `v.id, v.version_no, v.state, v.title, v.summary, v.audience, v.category_id, v.author_id, v.reviewer_id, v.review_state,
  v.change_note, v.machine_translated, v.created_at`

const (
	sqlLiveArticle = `SELECT a.id, a.created_by_id, a.owner_id FROM kb_articles a WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL`

	sqlVersionsFirst = `SELECT ` + versionCols + ` FROM kb_article_versions v WHERE v.workspace_id = $1 AND v.article_id = $2
  ORDER BY v.version_no DESC LIMIT $3`

	sqlVersionsBefore = `SELECT ` + versionCols + ` FROM kb_article_versions v WHERE v.workspace_id = $1 AND v.article_id = $2 AND v.version_no < $4
  ORDER BY v.version_no DESC LIMIT $3`

	sqlVersionOne = `SELECT ` + versionCols + `, v.body_json, coalesce(v.body_text, '') FROM kb_article_versions v
  WHERE v.workspace_id = $1 AND v.article_id = $2 AND v.version_no = $3`

	sqlInsertRestored = `INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, summary, body_json, body_text, category_id,
  audience, author_id, machine_translated, source_version_id, reviewed_human)
SELECT $3::uuid, s.workspace_id, s.article_id,
  (SELECT max(v.version_no) FROM kb_article_versions v WHERE v.workspace_id = s.workspace_id AND v.article_id = s.article_id) + 1,
  'draft', s.title, s.summary, $4::jsonb, $5::text, $6::uuid, $7::text, $8::uuid, s.machine_translated, s.source_version_id, false
FROM kb_article_versions s WHERE s.workspace_id = $1 AND s.id = $2 AND s.article_id = $9::uuid`
)
