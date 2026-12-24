package customers

// SQL of requests, links and the demand rollup. Every statement names workspace_id; RLS isolates the workspace as well.
const (
	reqCols = `r.id, r.workspace_id, r.customer_id, r.contact_id, r.source, r.source_ref, r.title, r.body_json, r.body_text, r.state, r.needs_priority,
  r.created_by_type, r.created_by_id, r.deleted_at, r.created_at, r.updated_at, r.version`

	sqlReqGet    = `SELECT ` + reqCols + ` FROM customer_requests r WHERE r.workspace_id = $1 AND r.id = $2`
	sqlReqLock   = `SELECT ` + reqCols + ` FROM customer_requests r WHERE r.workspace_id = $1 AND r.id = ANY($2::uuid[]) ORDER BY r.id FOR UPDATE OF r`
	sqlReqInsert = `INSERT INTO customer_requests AS r (id, workspace_id, customer_id, contact_id, source, source_ref, title, body_json, body_text, needs_priority, created_by_type, created_by_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, 'user', $11) RETURNING ` + reqCols
	sqlReqSave = `UPDATE customer_requests r SET contact_id = $3, title = $4, body_json = $5::jsonb, body_text = $6, state = $7, needs_priority = $8, version = r.version + 1
WHERE r.workspace_id = $1 AND r.id = $2 AND r.deleted_at IS NULL RETURNING ` + reqCols
	sqlReqSetDeleted = `UPDATE customer_requests r SET deleted_at = CASE WHEN $3 THEN now() ELSE NULL END, version = r.version + 1
WHERE r.workspace_id = $1 AND r.id = $2 RETURNING ` + reqCols
	sqlCustKeyShare = `SELECT c.id FROM customers c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL FOR KEY SHARE OF c`
	sqlReqContact   = `SELECT c.id FROM customer_contacts c WHERE c.workspace_id = $1 AND c.customer_id = $2 AND c.id = $3 FOR KEY SHARE OF c`

	sqlLinkIssues   = `SELECT issue_id FROM customer_request_issues WHERE workspace_id = $1 AND request_id = $2 ORDER BY issue_id`
	sqlLinkRequests = `SELECT request_id FROM customer_request_issues WHERE workspace_id = $1 AND issue_id = $2 ORDER BY request_id`
	sqlLinkInsert   = `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id, linked_by_id) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`
	sqlLinkRemove   = `DELETE FROM customer_request_issues WHERE workspace_id = $1 AND request_id = $2 AND issue_id = $3`
	sqlReqLinkCount = `SELECT count(*) FROM customer_request_issues WHERE workspace_id = $1 AND request_id = $2`
	// the live-request count under the issue support lock: links of deleted requests stay as inactive rows and do not count
	sqlIssueReqCount = `SELECT count(*) FROM customer_request_issues x JOIN customer_requests r ON (r.workspace_id, r.id) = (x.workspace_id, x.request_id)
WHERE x.workspace_id = $1 AND x.issue_id = $2 AND r.deleted_at IS NULL`
	sqlMoveDrop  = `DELETE FROM customer_request_issues s WHERE s.workspace_id = $1 AND s.issue_id = $2 AND EXISTS (SELECT 1 FROM customer_request_issues t WHERE t.workspace_id = s.workspace_id AND t.request_id = s.request_id AND t.issue_id = $3)`
	sqlMoveLinks = `UPDATE customer_request_issues SET issue_id = $3 WHERE workspace_id = $1 AND issue_id = $2`

	// visibility:exempt links of a restored request to issues that were soft-deleted meanwhile are removed (RULE-28); no issue data is read out
	sqlDropDeleted = `DELETE FROM customer_request_issues x WHERE x.workspace_id = $1 AND x.request_id = $2
AND EXISTS (SELECT 1 FROM issues i WHERE i.workspace_id = x.workspace_id AND i.id = x.issue_id AND i.deleted_at IS NOT NULL) RETURNING x.issue_id`

	// visibility:exempt lock only: the ids were authorized through the IssueAccess port or come from links; no column of the issue leaves
	sqlIssueShare = `SELECT i.id FROM issues i WHERE i.workspace_id = $1 AND i.id = ANY($2::uuid[]) ORDER BY i.id FOR SHARE OF i`
	// visibility:exempt creates the side row of a lazily created issue_support from the issue's own team
	sqlSupportEnsure = `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT o.workspace_id, o.id, o.team_id FROM (SELECT i.workspace_id, i.id, i.team_id FROM issues i
WHERE i.workspace_id = $1 AND i.id = ANY($2::uuid[]) ORDER BY i.id) o ON CONFLICT DO NOTHING`
	sqlSupportLock = `SELECT s.issue_id FROM issue_support s WHERE s.workspace_id = $1 AND s.issue_id = ANY($2::uuid[]) ORDER BY s.issue_id FOR UPDATE OF s`
	sqlDemandOf    = `SELECT demand_request_count, demand_customer_count, demand_revenue_cents FROM issue_support WHERE workspace_id = $1 AND issue_id = $2`

	sqlRollup = `WITH l AS (SELECT x.issue_id,x.customer_id FROM customer_request_issues x JOIN customer_requests r ON (r.workspace_id,r.id)=(x.workspace_id,x.request_id) WHERE x.workspace_id=$1 AND x.issue_id=ANY($2::uuid[]) AND r.deleted_at IS NULL), rc AS (SELECT issue_id,count(*)::int n FROM l GROUP BY issue_id), pc AS (SELECT d.issue_id,count(*)::int n,coalesce(sum(coalesce(c.arr_base_cents,0)),0) rev FROM (SELECT DISTINCT issue_id,customer_id FROM l) d JOIN customers c ON c.workspace_id=$1 AND c.id=d.customer_id GROUP BY d.issue_id), a AS (SELECT id,coalesce(rc.n,0) req,coalesce(pc.n,0) cust,coalesce(pc.rev,0) rev FROM unnest($2::uuid[]) id LEFT JOIN rc ON rc.issue_id=id LEFT JOIN pc ON pc.issue_id=id) UPDATE issue_support s SET demand_request_count=a.req,demand_customer_count=a.cust,demand_revenue_cents=a.rev FROM a WHERE s.workspace_id=$1 AND s.issue_id=a.id AND (s.demand_request_count,s.demand_customer_count,s.demand_revenue_cents) IS DISTINCT FROM (a.req,a.cust,a.rev) RETURNING s.issue_id`

	// currencies of the distinct customers of the ids that have an ARR and no base: a missing rate or an overflow; the caller checks the table
	sqlMissingCur = `SELECT DISTINCT c.currency::text FROM (SELECT DISTINCT x.customer_id FROM customer_request_issues x JOIN customer_requests r ON (r.workspace_id,r.id)=(x.workspace_id,x.request_id)
WHERE x.workspace_id=$1 AND x.issue_id=ANY($2::uuid[]) AND r.deleted_at IS NULL) d JOIN customers c ON c.workspace_id=$1 AND c.id=d.customer_id
WHERE c.arr_cents IS NOT NULL AND c.arr_base_cents IS NULL AND c.currency IS NOT NULL ORDER BY 1`
)

// reconcile statements (customer.demand_reconcile)
const (
	sqlDemandNext = `SELECT id FROM (SELECT issue_id AS id FROM customer_request_issues WHERE workspace_id = $1 AND issue_id > $2
UNION SELECT issue_id FROM issue_support WHERE workspace_id = $1 AND issue_id > $2 AND (demand_request_count > 0 OR demand_customer_count > 0 OR demand_revenue_cents > 0)) u ORDER BY id LIMIT $3`
	sqlDemandNextCust = `SELECT DISTINCT issue_id FROM customer_request_issues WHERE workspace_id = $1 AND customer_id = $4 AND issue_id > $2 ORDER BY issue_id LIMIT $3`
	sqlDemandLock     = `SELECT s.issue_id FROM issue_support s WHERE s.workspace_id = $1 AND s.issue_id = ANY($2::uuid[]) ORDER BY s.issue_id FOR UPDATE OF s SKIP LOCKED`
	// visibility:exempt which of the ids the job role sees at all (RLS hides restricted issues): the rest is reported, never zeroed
	// the issue_support rows that exist (committed): the job never creates one
	sqlDemandExist = `SELECT s.issue_id FROM issue_support s WHERE s.workspace_id = $1 AND s.issue_id = ANY($2::uuid[])`
	sqlDemandSeen  = `SELECT i.id FROM issues i WHERE i.workspace_id = $1 AND i.id = ANY($2::uuid[])`
)

// visibility:exempt reads only the merge pointer of an issue the caller already holds a link for
const sqlMergedInto = `SELECT merged_into_issue_id FROM issues WHERE workspace_id = $1 AND id = $2 AND merged_into_issue_id IS NOT NULL`

const sqlDistinctCustomers = `SELECT count(DISTINCT x.customer_id) FROM customer_request_issues x JOIN customer_requests r ON (r.workspace_id, r.id) = (x.workspace_id, x.request_id)
WHERE x.workspace_id = $1 AND x.issue_id = ANY($2::uuid[]) AND r.deleted_at IS NULL`

const sqlDemandCustomers = `SELECT c.id, c.name, t.key, count(*)::int, c.arr_base_cents FROM customer_request_issues x
JOIN customer_requests r ON (r.workspace_id, r.id) = (x.workspace_id, x.request_id) JOIN customers c ON (c.workspace_id, c.id) = (x.workspace_id, x.customer_id)
LEFT JOIN customer_tiers t ON (t.workspace_id, t.id) = (c.workspace_id, c.tier_id)
WHERE x.workspace_id = $1 AND x.issue_id = $2 AND r.deleted_at IS NULL GROUP BY c.id, c.name, t.key, c.arr_base_cents ORDER BY c.name, c.id`
