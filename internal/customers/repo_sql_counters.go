package customers

// SQL of the counters. The statements name workspace_id; RLS isolates the workspace as well.
//
// KNOWN UNDERCOUNT (review round 1, P1): the jobs run as the app role, and the restrictive policy issues.security_level_guard hides issues with a
// security level from them, so the cached counters exclude those issues. The module has no sanctioned way to read them (no TxOptions option, no definer
// function; GUCs and SET ROLE are forbidden). Fail-safe: count what the role sees; TestCountersUndercountRestrictedIssuesAsTheAppRole pins it. Lane A must
// provide an elevated issue read (a TxOptions option or a definer counter function owned by the security module); then this test flips to the true value.
const (
	sqlCounterLock = `SELECT id FROM customers WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE SKIP LOCKED`
	sqlCounterLive = `SELECT EXISTS (SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL)`

	// visibility:exempt derived counters are over all issues of the customer by design (F14 6.5: no title leaks); literal F14 8.5: no archived or merged exclusion
	sqlCounterRefresh = `UPDATE customers c SET open_issue_count = s.open_cnt, breached_open_count = s.breached_cnt
FROM (SELECT (count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled')))::int AS open_cnt,
             (count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled') AND p.sla_state = 'breached'))::int AS breached_cnt
      FROM issues i LEFT JOIN issue_support p ON p.workspace_id = i.workspace_id AND p.issue_id = i.id
      WHERE i.workspace_id = $1 AND i.customer_id = $2 AND i.deleted_at IS NULL) s
WHERE c.workspace_id = $1 AND c.id = $2 AND (c.open_issue_count, c.breached_open_count) IS DISTINCT FROM (s.open_cnt, s.breached_cnt)`

	sqlCounterActivity = `UPDATE customers SET last_activity_at = $3 WHERE workspace_id = $1 AND id = $2 AND (last_activity_at IS NULL OR last_activity_at < $3)`

	sqlReconcileNext = `SELECT id FROM customers WHERE workspace_id = $1 AND deleted_at IS NULL AND id > $2 ORDER BY id LIMIT $3`
	sqlReconcileLock = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL ORDER BY id FOR UPDATE SKIP LOCKED`

	sqlReconcileLive = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`

	// visibility:exempt same derived counters as sqlCounterRefresh, set-based over the locked ids
	sqlReconcileApply = `UPDATE customers c SET open_issue_count = s.open_cnt, breached_open_count = s.breached_cnt
FROM (SELECT k.id, (count(*) FILTER (WHERE i.id IS NOT NULL AND i.status_category NOT IN ('completed', 'canceled')))::int AS open_cnt,
             (count(*) FILTER (WHERE i.id IS NOT NULL AND i.status_category NOT IN ('completed', 'canceled') AND p.sla_state = 'breached'))::int AS breached_cnt
      FROM unnest($2::uuid[]) AS k(id)
      LEFT JOIN issues i ON i.workspace_id = $1 AND i.customer_id = k.id AND i.deleted_at IS NULL
      LEFT JOIN issue_support p ON p.workspace_id = i.workspace_id AND p.issue_id = i.id
      GROUP BY k.id) s
WHERE c.workspace_id = $1 AND c.id = s.id AND (c.open_issue_count, c.breached_open_count) IS DISTINCT FROM (s.open_cnt, s.breached_cnt)`
)
