//go:build dbtest

package security

// plan says how a tenant table the app role cannot INSERT into is seeded: sql is the definer interface the app role really uses (run as
// the app role under the tenant context), owner means generated INSERTs through the declared owner step. A seeding failure of any other
// table is a defect of the suite and fails the run; a plan needs an approval (the removal test fails once the app role may INSERT).
type plan struct {
	sql, why string
	owner    bool
	oneRow   bool // the table holds one row per workspace: a second row layout is not applicable (see statements)
}

const (
	auditWrite = `SELECT audit.write('probe', 'log', 'success', 'probe', gen_random_uuid(), '{}'::jsonb)`
	noAppWrite = "the app role has deliberately no INSERT privilege on the table: "
	viaOwner   = noAppWrite + "rows are seeded through the owner step and read isolation is tested"
	viaApp     = "the app role can write the table, but a generated INSERT cannot satisfy its foreign keys: the seed is one reviewed statement run as the app role"
	viaDefiner = noAppWrite + "rows are seeded through its definer interface, as the app does"
)

var seedPlans = map[string]plan{
	"public.audit_log":                       {sql: auditWrite, why: viaDefiner + " audit.write"},
	"public.audit_payloads":                  {sql: auditWrite, why: viaDefiner + " audit.write"},
	"public.workspace_sync":                  {sql: `SELECT ops.next_sync_id(1)`, why: viaDefiner + " ops.next_sync_id"},
	"public.consumer_inbox":                  {sql: `SELECT ops.claim_consumer_inbox('u29-probe', gen_random_uuid())`, why: viaDefiner + " ops.claim_consumer_inbox"},
	"public.audit_chain_heads":               {owner: true, oneRow: true, why: viaOwner + " (written only by the sealer as draqen_system)"},
	"public.audit_anchors":                   {owner: true, why: viaOwner + " (written only by the anchor writer as draqen_system; the app reads)"},
	"public.daily_job_runs":                  {owner: true, why: viaOwner + " (system-only table)"},
	"public.feature_flags":                   {owner: true, why: viaOwner + " (the app reads the view feature_flags_effective)"},
	"public.rate_limit_buckets":              {owner: true, why: viaOwner + " (reached only through ops.limiter_merge_bucket and ops.limiter_read_bucket, which the Postgres store of U97 calls)"},
	"public.rate_limit_overrides":            {owner: true, why: viaOwner + " (app SELECT only)"},
	"public.workspace_plans":                 {owner: true, oneRow: true, why: viaOwner + " (app SELECT only)"},
	"public.workspace_entitlement_overrides": {owner: true, why: viaOwner + " (app SELECT only)"},
	"public.managed_secrets":                 {sql: `WITH ids AS (SELECT gen_random_uuid() AS sid, gen_random_uuid() AS vid), s AS (INSERT INTO public.managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) SELECT sid, nullif(current_setting('app.workspace_id', true), '')::uuid, 'probe', md5(random()::text), 'generic', vid FROM ids RETURNING id), v AS (INSERT INTO public.managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT vid, nullif(current_setting('app.workspace_id', true), '')::uuid, sid, 1, 'active' FROM ids RETURNING id) SELECT true`, why: viaApp + " (the deferred circular FK to its versions needs both rows in one statement)"},
	"public.managed_secret_versions":         {sql: `WITH ids AS (SELECT gen_random_uuid() AS sid, gen_random_uuid() AS vid), s AS (INSERT INTO public.managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) SELECT sid, nullif(current_setting('app.workspace_id', true), '')::uuid, 'probe', md5(random()::text), 'generic', vid FROM ids RETURNING id), v AS (INSERT INTO public.managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT vid, nullif(current_setting('app.workspace_id', true), '')::uuid, sid, 1, 'active' FROM ids RETURNING id) SELECT true`, why: viaApp + " (a version needs its secret, which needs a version: one statement)"},
	"public.glossary_entries":                {sql: `WITH t AS (INSERT INTO public.teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'T' || upper(substr(md5(random()::text), 1, 8)), 'probe', 'a') RETURNING id, workspace_id), g AS (INSERT INTO public.glossaries (id, workspace_id, name, scope, team_id) SELECT gen_random_uuid(), workspace_id, md5(random()::text), 'team', id FROM t RETURNING id, workspace_id) INSERT INTO public.glossary_entries (id, workspace_id, glossary_id, source_lang, term, term_normalized) SELECT gen_random_uuid(), workspace_id, id, 'en', 'probe term', md5(random()::text) FROM g RETURNING true`, why: viaApp + " (an entry needs a glossary row of the same workspace)"},
	"public.invoices":                        {sql: `WITH s AS (INSERT INTO public.subscriptions (id, workspace_id, billing_provider, external_customer_id, external_subscription_id, status, plan_key, interval, seats, unit_price_cents, currency, period_start, period_end, last_synced_at) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'manual', md5(random()::text), md5(random()::text), 'canceled', 'free', 'month', 1, 0, 'USD', now(), now(), now()) RETURNING id) INSERT INTO public.invoices (id, workspace_id, subscription_id, external_invoice_id, status, currency, subtotal_cents, total_cents) SELECT gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, id, md5(random()::text), 'draft', 'USD', 0, 0 FROM s RETURNING true`, owner: true, why: viaOwner + " (app SELECT only; the owner step also creates the subscription the invoice mirrors)"},
	"public.user_integration_accounts":       {sql: `WITH i AS (INSERT INTO public.integrations (id, workspace_id, type, name, auth_method) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'github', 'probe', 'token') RETURNING id, workspace_id) INSERT INTO public.user_integration_accounts (id, workspace_id, user_id, integration_id, external_user_id) SELECT gen_random_uuid(), workspace_id, '00000000-0000-0000-0000-0000000000c9', id, md5(random()::text) FROM i RETURNING true`, why: viaApp + " (a row needs its parent row of the same workspace)"},
	"public.rules":                           {sql: `INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, md5(random()::text), 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9') RETURNING true`, why: viaApp + " (owner_id names a user: foreign key since F00-U108 follow-up, the row names the suite user)"},
	"public.rule_schedules":                  {sql: `WITH r AS (INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, md5(random()::text), 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9') RETURNING id, workspace_id) INSERT INTO public.rule_schedules (rule_id, workspace_id, kind, interval_s) SELECT id, workspace_id, 'interval', 300 FROM r RETURNING true`, why: viaApp + " (a row needs its parent row of the same workspace)"},
	"public.rule_references":                 {sql: `WITH r AS (INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, md5(random()::text), 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9') RETURNING id, workspace_id) INSERT INTO public.rule_references (workspace_id, rule_id, ref_type, ref_id, path) SELECT workspace_id, id, 'status', gen_random_uuid(), '/a' FROM r RETURNING true`, why: viaApp + " (a row needs its parent row of the same workspace)"},
	"public.rule_chain_visits":               {sql: `WITH r AS (INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, md5(random()::text), 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9') RETURNING id, workspace_id) INSERT INTO public.rule_chain_visits (chain_id, rule_id, workspace_id, depth) SELECT gen_random_uuid(), id, workspace_id, 0 FROM r RETURNING true`, why: viaApp + " (a row needs its parent row of the same workspace)"},
	"public.rule_delays":                     {sql: `WITH r AS (INSERT INTO public.rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, md5(random()::text), 'schedule', '{}'::jsonb, decode('00', 'hex'), 'a', '00000000-0000-0000-0000-0000000000c9') RETURNING id, workspace_id) INSERT INTO public.rule_delays (id, workspace_id, rule_id, rule_version_no, run_id, run_created_at, step_id, resume_path, subject_type, subject_id, context, chain_id, chain_depth, resume_at) SELECT gen_random_uuid(), workspace_id, id, 1, gen_random_uuid(), now(), 's', '/p', 'issue', gen_random_uuid(), '{}'::jsonb, gen_random_uuid(), 0, now() + interval '1 day' FROM r RETURNING true`, why: viaApp + " (a row needs its parent row of the same workspace)"},
	"public.purge_runs":                      {owner: true, why: viaOwner + " (app SELECT only; the run log is written by the system role)"},
	"public.voucher_redemptions":             {owner: true, oneRow: true, why: viaOwner + " (app SELECT only; written by billing.redeem_voucher)"},
	"public.workspace_discounts":             {owner: true, why: viaOwner + " (app SELECT only)"},
	"public.seat_snapshots":                  {owner: true, why: viaOwner + " (app SELECT only)"},
	"public.billing_events":                  {owner: true, why: viaOwner + " (app SELECT only)"},
	"public.subscriptions":                   {owner: true, why: viaOwner + " (app SELECT only)"},
}

// oneRowTables hold one row per workspace or per (workspace, context user) and the app role writes them itself (no seedPlans entry): only the first row layout is
// valid, the others would repeat the key (F00-U65, user_cursors; the suite acts for the single member suiteUser; F00-U105, config_epochs: one row per workspace).
var oneRowTables = map[string]bool{"public.user_cursors": true, "public.config_epochs": true, "public.translation_settings": true}

func seedReasons() map[string]string {
	m := map[string]string{}
	for k, p := range seedPlans {
		m[k] = p.why
	}
	return m
}
