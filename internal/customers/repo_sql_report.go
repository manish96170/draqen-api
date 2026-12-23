package customers

// SQL of groups, summary and the activity feed. Every statement names workspace_id; RLS isolates the workspace as well.

// visibility:exempt the summary is one customer the service already authorized through the composer; the counters are over all issues by design (F14 6.5: no title leaks)
const sqlSummary = `SELECT
  count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled')),
  count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled') AND s.sla_state = 'breached'),
  count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled') AND s.sla_state = 'at_risk'),
  count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled') AND i.id IN (SELECT p.issue_id FROM issue_sla_pauses p WHERE p.workspace_id = $1
    AND p.resumed_at IS NULL AND p.reason_key = 'waiting_on_customer')),
  count(*) FILTER (WHERE i.completed_at >= now() - interval '30 days'),
  count(*) FILTER (WHERE i.created_at >= now() - interval '30 days')
FROM issues i LEFT JOIN issue_support s ON s.workspace_id = i.workspace_id AND s.issue_id = i.id
WHERE i.workspace_id = $1 AND i.customer_id = $2 AND i.deleted_at IS NULL`

const (
	sqlSummaryReq = `SELECT (SELECT count(*) FROM customer_requests r WHERE r.workspace_id = $1 AND r.customer_id = $2 AND r.deleted_at IS NULL AND r.state = 'open'),
  (SELECT round(avg(s.score), 2)::text FROM csat_responses s WHERE s.workspace_id = $1 AND s.customer_id = $2 AND s.created_at >= now() - interval '90 days'),
  c.last_activity_at, c.health_band FROM customers c WHERE c.workspace_id = $1 AND c.id = $2`
	sqlActivityPos   = `SELECT e.created_at FROM customer_events e WHERE e.workspace_id = $1 AND e.customer_id = $2 AND e.id = $3`
	sqlActivityCols  = `SELECT e.id, e.event_type, e.actor_type, e.actor_id, e.payload, e.created_at FROM customer_events e WHERE e.workspace_id = $1 AND e.customer_id = $2`
	sqlActivityTail  = ` ORDER BY e.created_at DESC, e.id DESC LIMIT `
	sqlActivityFirst = sqlActivityCols + sqlActivityTail + `$3`
	sqlActivityNext  = sqlActivityCols + ` AND (e.created_at, e.id) < ($3, $4)` + sqlActivityTail + `$5`
)

// sqlLinkedHead is the linked_issue_count: the distinct issues linked from the customer's requests that the composed issue.read predicate lets through.
const sqlLinkedHead = `SELECT count(*) FROM issues i WHERE i.id IN (SELECT l.issue_id FROM customer_request_issues l WHERE l.workspace_id = `
