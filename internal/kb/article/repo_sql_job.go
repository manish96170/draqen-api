// kb:authoring

package article

// SQL of the due jobs. Every tenant statement names workspace_id; RLS isolates the workspace as well.
const (
	sqlReviewDueOlder = `SELECT count(*) FROM kb_articles a WHERE a.workspace_id = $1 AND a.status = 'published' AND a.deleted_at IS NULL AND a.review_due_at >= $2 AND a.review_due_at < $3`
	sqlClaimDue       = `SELECT r_workspace, r_id FROM planning.claim_due_kb_publications($1)`

	sqlScheduleState = `SELECT a.scheduled_publish_at, a.scheduled_by_id, a.publish_attempts, a.publish_first_due_at FROM kb_articles a WHERE a.workspace_id = $1 AND a.id = $2`

	sqlRetryLater = `UPDATE kb_articles a SET scheduled_publish_at = $3, publish_attempts = $4
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL AND a.scheduled_publish_at = $5 AND a.publish_attempts = $6`

	sqlEndStuck = `UPDATE kb_articles a SET scheduled_publish_at = NULL, scheduled_by_id = NULL, publish_attempts = 0, publish_first_due_at = NULL
WHERE a.workspace_id = $1 AND a.id = $2 AND a.deleted_at IS NULL AND a.scheduled_publish_at = $3 AND a.publish_attempts = $4`

	sqlReviewDue = `SELECT a.id, a.owner_id, a.review_due_at FROM kb_articles a
WHERE a.workspace_id = $1 AND a.status = 'published' AND a.deleted_at IS NULL AND a.review_due_at <= $2 AND (a.review_due_at, a.id) > ($3, $4)
ORDER BY a.review_due_at, a.id LIMIT $5`

	sqlReviewDueShare = `SELECT a.id, a.owner_id, a.review_due_at FROM kb_articles a
WHERE a.workspace_id = $1 AND a.id = $2 AND a.status = 'published' AND a.deleted_at IS NULL AND a.review_due_at IS NOT NULL FOR SHARE`
)
