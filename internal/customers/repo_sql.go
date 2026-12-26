package customers

// SQL of the customer store. Every statement names workspace_id; RLS isolates the workspace as well. The reads of the visibility composer are built
// in repo_get.go and repo_list.go (the composed predicate carries workspace_id and deleted_at).

const cols = `c.id, c.workspace_id, c.name, c.slug, c.status, c.tier_id, c.organization_id, c.owner_id, c.description_json, c.description_text,
  c.website_url, c.logo_file_id, c.contract_plan, c.contract_start::text, c.contract_end::text, c.arr_cents, c.currency::text, c.arr_base_cents,
  c.arr_base_fx_version, c.visibility_mode, c.visibility_filter, c.hide_label_id, c.assignee_display, c.sla_policy_id, c.sla_calendar_id,
  c.health_score, c.health_band, c.health_computed_at, c.open_issue_count, c.breached_open_count, c.last_activity_at, c.merged_into_customer_id,
  c.origin, c.origin_source, c.version, c.archived_at, c.created_at, c.updated_at, c.visibility_filter_version`

const (
	sqlLockCreate   = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlDefaultTier  = `SELECT t.id FROM customer_tiers t WHERE t.workspace_id = $1 AND t.is_default AND t.archived_at IS NULL FOR SHARE OF t`
	sqlTierUsable   = `SELECT EXISTS (SELECT 1 FROM customer_tiers t WHERE t.workspace_id = $1 AND t.id = $2 AND t.archived_at IS NULL FOR SHARE OF t)`
	sqlOwnerOK      = `SELECT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = $1 AND m.user_id = $2 AND m.member_type = 'internal' AND m.status = 'active')`
	sqlCountCounted = `SELECT count(*) FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL AND c.archived_at IS NULL`
	sqlNameTaken    = `SELECT EXISTS (SELECT 1 FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND c.merged_into_customer_id IS NULL AND lower(c.name) = lower($2) AND c.id <> $3)`
	sqlSlugsTaken   = `SELECT c.slug FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND c.slug = ANY($2::text[]) AND c.id <> $3`
	sqlLookup       = `SELECT ` + cols + ` FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND (($2::uuid IS NOT NULL AND c.id = $2) OR ($2::uuid IS NULL AND c.slug = $3))`
	sqlGetLock      = `SELECT ` + cols + ` FROM customers c WHERE c.workspace_id = $1 AND c.deleted_at IS NULL AND (($2::uuid IS NOT NULL AND c.id = $2) OR ($2::uuid IS NULL AND c.slug = $3)) FOR UPDATE OF c`
)

const sqlInsert = `INSERT INTO customers AS c (id, workspace_id, name, slug, status, tier_id, organization_id, owner_id, description_json, description_text,
  website_url, contract_plan, contract_start, contract_end, arr_cents, currency, arr_base_cents, arr_base_fx_version)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11, $12, $13::date, $14::date, $15, $16, $17, $18)
ON CONFLICT DO NOTHING RETURNING ` + cols

const sqlUpdate = `UPDATE customers AS c SET name = $3, slug = $4, status = $5, tier_id = $6, owner_id = $7, description_json = $8::jsonb, description_text = $9,
  website_url = $10, logo_file_id = $11, contract_plan = $12, contract_start = $13::date, contract_end = $14::date, arr_cents = $15, currency = $16,
  arr_base_cents = $17, arr_base_fx_version = $18, sla_policy_id = $19, sla_calendar_id = $20, version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.version = $21 RETURNING ` + cols

const (
	sqlLifeArchive = `UPDATE customers AS c SET archived_at = now(), status = 'archived', version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.version = $3 RETURNING ` + cols
	sqlLifeRestore = `UPDATE customers AS c SET archived_at = NULL, status = 'active', version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.version = $3 RETURNING ` + cols
	sqlLifeDelete = `UPDATE customers AS c SET deleted_at = now(), version = c.version + 1
WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.version = $3 RETURNING ` + cols
	sqlActiveMembers = `SELECT EXISTS (SELECT 1 FROM customer_contacts m WHERE m.workspace_id = $1 AND m.customer_id = $2 AND m.archived_at IS NULL AND m.status IN ('active', 'invited'))`
	sqlLockShare     = `SELECT ` + cols + ` FROM customers c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL FOR SHARE OF c`
)
