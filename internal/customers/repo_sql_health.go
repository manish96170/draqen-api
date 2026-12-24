package customers

// SQL of the health layer. Every statement names workspace_id; RLS isolates the workspace as well.
//
// QD-14 (risk, not fixed): the jobs run as the app role and the restrictive policy issues.security_level_guard hides issues under a security level, so the
// issue-based signals (escalations, breaches, volume) undercount there. The CSAT query reads csat_responses (tenant-only) by customer: disclosure review
// pending, no elevated path is added.
const (
	sqlHealthLock       = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlHealthLockShared = `SELECT pg_advisory_xact_lock_shared(hashtextextended($1::text, 0))`

	sqlHealthCfg = `SELECT id, is_enabled, window_days, weights::text, bands::text, signal_params::text, recompute_cron, version FROM customer_health_configs WHERE workspace_id = $1`

	sqlHealthCfgUpsert = `INSERT INTO customer_health_configs (id, workspace_id, is_enabled, window_days, weights, bands, signal_params, recompute_cron, version)
VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb, $8, 1)
ON CONFLICT (workspace_id) DO UPDATE SET is_enabled = EXCLUDED.is_enabled, window_days = EXCLUDED.window_days, weights = EXCLUDED.weights, bands = EXCLUDED.bands,
  signal_params = EXCLUDED.signal_params, recompute_cron = EXCLUDED.recompute_cron, version = customer_health_configs.version + 1
RETURNING id, version`

	// RULE-30: only live, active customers are scored; merged-away ones never.
	// the clear pass covers every customer that holds a health value, whatever its state
	sqlHealthNextAll = `SELECT id FROM customers WHERE workspace_id = $1 AND id > $2 ORDER BY id LIMIT $3`

	sqlHealthLockRows = `SELECT id, slug, version, owner_id, health_score, health_band, health_revision FROM customers
WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL AND merged_into_customer_id IS NULL AND status = 'active' ORDER BY id FOR UPDATE SKIP LOCKED`
	sqlHealthLive = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL AND merged_into_customer_id IS NULL AND status = 'active'`

	sqlHealthLockAll = `SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2::uuid[]) ORDER BY id FOR UPDATE SKIP LOCKED`
	// rows of the batch that cannot be scored any more (archived, merged away, deleted) lose a stale score; locked rows are skipped (the next run repairs them)
	sqlHealthClearUnscoreable = `WITH l AS (SELECT id FROM customers WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND NOT (deleted_at IS NULL AND merged_into_customer_id IS NULL AND status = 'active')
  AND (health_score IS NOT NULL OR health_band IS NOT NULL OR health_signals IS NOT NULL OR health_computed_at IS NOT NULL) ORDER BY id FOR UPDATE SKIP LOCKED)
UPDATE customers c SET health_score = NULL, health_band = NULL, health_signals = NULL, health_computed_at = NULL FROM l WHERE c.workspace_id = $1 AND c.id = l.id`
	sqlHealthClear = `UPDATE customers SET health_score = NULL, health_band = NULL, health_signals = NULL, health_computed_at = NULL
WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND (health_score IS NOT NULL OR health_band IS NOT NULL OR health_signals IS NOT NULL OR health_computed_at IS NOT NULL)`

	// visibility:exempt derived signal over all issues of the customers by design (like the counters)
	sqlSigEscalations = `SELECT i.customer_id, count(*) FROM issues i JOIN issue_support p ON p.workspace_id = i.workspace_id AND p.issue_id = i.id
WHERE i.workspace_id = $1 AND i.customer_id = ANY($2::uuid[]) AND i.deleted_at IS NULL AND i.status_category NOT IN ('completed', 'canceled')
  AND p.sla_state IN ('at_risk', 'breached') GROUP BY i.customer_id`
	sqlSigBreaches = `SELECT i.customer_id, count(DISTINCT s.issue_id) FROM issue_sla s JOIN issues i ON i.workspace_id = s.workspace_id AND i.id = s.issue_id
WHERE s.workspace_id = $1 AND s.breached_at >= $3 AND i.customer_id = ANY($2::uuid[]) AND i.deleted_at IS NULL GROUP BY i.customer_id`
	sqlSigCSAT  = `SELECT customer_id, sum(score)::bigint, count(*) FROM csat_responses WHERE workspace_id = $1 AND customer_id = ANY($2::uuid[]) AND created_at >= $3 GROUP BY customer_id`
	sqlSigTrend = `SELECT customer_id, (count(*) FILTER (WHERE created_at >= $4))::bigint, (count(*) FILTER (WHERE created_at < $4))::bigint FROM issues
WHERE workspace_id = $1 AND customer_id = ANY($2::uuid[]) AND created_at >= $3 AND deleted_at IS NULL GROUP BY customer_id`

	sqlHealthSave = `UPDATE customers c SET health_score = r.score, health_band = r.band, health_signals = r.signals, health_computed_at = $3,
  health_revision = c.health_revision + (CASE WHEN r.crossed THEN 1 ELSE 0 END)
FROM jsonb_to_recordset($2::jsonb) AS r(id uuid, score int, band text, signals jsonb, crossed boolean)
WHERE c.workspace_id = $1 AND c.id = r.id`

	sqlHealthSignals = `SELECT health_signals, health_score, health_band, health_computed_at FROM customers WHERE workspace_id = $1 AND id = $2`
)
