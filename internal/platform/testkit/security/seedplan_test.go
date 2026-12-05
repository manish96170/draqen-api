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
}

// oneRowTables hold one row per workspace or per (workspace, context user) and the app role writes them itself (no seedPlans entry): only the first row layout is
// valid, the others would repeat the key (F00-U65, user_cursors; the suite acts for the single member suiteUser; F00-U105, config_epochs: one row per workspace).
var oneRowTables = map[string]bool{"public.user_cursors": true, "public.config_epochs": true}

func seedReasons() map[string]string {
	m := map[string]string{}
	for k, p := range seedPlans {
		m[k] = p.why
	}
	return m
}
