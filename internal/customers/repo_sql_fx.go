package customers

// SQL of the FX layer. Every statement names workspace_id; RLS isolates the workspace as well.

const (
	sqlFXLock       = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlFXLockShared = `SELECT pg_advisory_xact_lock_shared(hashtextextended($1::text, 0))`
	// live = not deleted and not merged away; a customer without ARR has no currency to rate.
	sqlFXMissing = `SELECT DISTINCT c.currency::text FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL
  AND c.arr_cents IS NOT NULL AND c.currency <> $2 AND NOT (c.currency::text = ANY($3::text[])) ORDER BY 1 LIMIT $4`
	sqlFXMissingCount = `SELECT count(*) FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL
  AND c.arr_cents IS NOT NULL AND c.currency <> $2 AND NOT (c.currency::text = ANY($3::text[]))`
	sqlRebaseBatch = `SELECT c.id, c.arr_cents, c.currency::text FROM customers c WHERE c.workspace_id = $1 AND c.arr_cents IS NOT NULL AND c.currency IS NOT NULL AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL
  AND c.arr_base_fx_version IS DISTINCT FROM $2 ORDER BY c.id LIMIT $3 FOR UPDATE OF c SKIP LOCKED`
	sqlRebasePending = `SELECT count(*) FROM customers c WHERE c.workspace_id = $1 AND c.arr_cents IS NOT NULL AND c.currency IS NOT NULL AND c.deleted_at IS NULL
  AND c.merged_into_customer_id IS NULL AND c.arr_base_fx_version IS DISTINCT FROM $2`
	sqlRebaseApply = `UPDATE customers c SET arr_base_cents = u.base, arr_base_fx_version = $2 FROM unnest($3::uuid[], $4::bigint[]) AS u(id, base)
WHERE c.workspace_id = $1 AND c.id = u.id`
	sqlCustomerLive  = `SELECT EXISTS (SELECT 1 FROM customers c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL)`
	sqlHealthEnabled = `SELECT coalesce((SELECT h.is_enabled FROM customer_health_configs h WHERE h.workspace_id = $1), false)`
)
