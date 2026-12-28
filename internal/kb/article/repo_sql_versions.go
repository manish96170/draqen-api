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
)
