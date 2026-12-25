package customers

// SQL of the visibility settings. Every statement names workspace_id; RLS isolates the workspace as well.

const (
	sqlLabelKeyShare = `SELECT EXISTS (SELECT 1 FROM labels l WHERE l.workspace_id = $1 AND l.id = $2 FOR KEY SHARE OF l)`
	sqlSaveVis       = `UPDATE customers AS c SET visibility_mode = $3, visibility_filter = $4::jsonb, hide_label_id = $5, assignee_display = $6,
  visibility_filter_version = c.visibility_filter_version + $7, version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.version = $8 RETURNING ` + cols
	sqlMemberCount = `SELECT count(*) FROM customer_contacts m WHERE m.workspace_id = $1 AND m.customer_id = $2 AND m.archived_at IS NULL AND m.status IN ('active', 'invited')`
	// sqlHidden is true for an issue that carries the hide label or one of its children (RULE-50: the hide label beats everything).
	sqlHidden = `EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.workspace_id = il.workspace_id AND l.id = il.label_id
  WHERE il.workspace_id = i.workspace_id AND il.issue_id = i.id AND (l.id = %s OR l.parent_label_id = %s))`
	sqlShared = `EXISTS (SELECT 1 FROM issue_shares s WHERE s.workspace_id = i.workspace_id AND s.issue_id = i.id AND s.customer_id = i.customer_id
  AND s.revoked_at IS NULL AND (s.expires_at IS NULL OR s.expires_at > now()))`
)
