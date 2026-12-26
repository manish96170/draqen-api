// kb:authoring

package article

// SQL of the review and publish writers. Every statement names workspace_id; RLS isolates the workspace as well. The content hash of
// RULE-10 is md5(body_json || title || summary): sqlDecideReview stores it and the draft column of repo_sql.go (ReviewCurrent) checks it.

const (
	sqlSetStatus = `UPDATE kb_articles a SET status = $3, version = a.version + 1 WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

	sqlRequestReview = `UPDATE kb_article_versions d SET state = 'in_review', review_state = 'requested', reviewer_id = $3, review_comment = NULL, review_hash = NULL,
  change_note = coalesce($4, d.change_note) WHERE d.workspace_id = $1 AND d.id = $2`

	sqlDecideReview = `UPDATE kb_article_versions d SET state = 'draft', review_state = $3, reviewer_id = $4, review_comment = $5,
  review_hash = CASE WHEN $3 = 'approved' THEN md5(d.body_json::text || d.title || coalesce(d.summary, '')) ELSE NULL END,
  reviewed_human = d.reviewed_human OR ($3 = 'approved' AND d.machine_translated)
WHERE d.workspace_id = $1 AND d.id = $2`

	sqlResetReview = `UPDATE kb_article_versions d SET state = 'draft', review_state = NULL, review_hash = NULL WHERE d.workspace_id = $1 AND d.id = $2 AND d.state = 'in_review'`

	sqlSupersede = `UPDATE kb_article_versions d SET state = 'superseded' WHERE d.workspace_id = $1 AND d.id = $2 AND d.state = 'published'`

	sqlPublishVersion = `UPDATE kb_article_versions d SET state = 'published', change_note = coalesce($3, d.change_note), category_id = a.category_id, audience = a.audience
FROM kb_articles a WHERE a.workspace_id = d.workspace_id AND a.id = d.article_id AND d.workspace_id = $1 AND d.id = $2`

	sqlCopyAsDraft = `INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, summary, body_json, body_text, category_id, audience,
  author_id, machine_translated, reviewed_human)
SELECT $3, s.workspace_id, s.article_id, (SELECT max(v.version_no) FROM kb_article_versions v WHERE v.workspace_id = s.workspace_id AND v.article_id = s.article_id) + 1,
  'draft', s.title, s.summary, s.body_json, s.body_text, s.category_id, s.audience, $4, s.machine_translated, s.reviewed_human
FROM kb_article_versions s WHERE s.workspace_id = $1 AND s.id = $2`

	sqlPublishHead = `UPDATE kb_articles a SET status = 'published', title = v.title, summary = v.summary, body_json = v.body_json, body_text = v.body_text,
  published_version_id = v.id, draft_version_id = NULL, published_at = coalesce(a.published_at, $4), scheduled_publish_at = NULL, scheduled_by_id = NULL,
  publish_attempts = 0, publish_first_due_at = NULL, review_due_at = $5, etag = $6, is_machine_translated_draft = false, version = a.version + 1
FROM kb_article_versions v WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL AND v.workspace_id = a.workspace_id AND v.id = $3 RETURNING a.version`

	sqlDemote = `UPDATE kb_articles a SET status = $3, archived_at = $4, scheduled_publish_at = NULL, scheduled_by_id = NULL, publish_attempts = 0,
  publish_first_due_at = NULL, version = a.version + 1 WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

	sqlSetSchedule = `UPDATE kb_articles a SET scheduled_publish_at = $3, scheduled_by_id = $4, publish_attempts = 0, publish_first_due_at = $3, version = a.version + 1
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

	sqlClearSchedule = `UPDATE kb_articles a SET scheduled_publish_at = NULL, scheduled_by_id = NULL, publish_attempts = 0, publish_first_due_at = NULL, version = a.version + 1
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

	sqlSetReviewDue = `UPDATE kb_articles a SET review_due_at = $3, version = a.version + 1 WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL RETURNING a.version`

	sqlBumpSite = `UPDATE kb_sites s SET content_version = s.content_version + 1, version = s.version + 1 WHERE s.workspace_id = $1 AND s.is_public_enabled`
)
