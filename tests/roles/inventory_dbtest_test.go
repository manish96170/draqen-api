//go:build dbtest

package roles

import (
	"sort"
	"strings"
	"testing"
)

// definerTable is the complete inventory of SECURITY DEFINER functions of the database: signature, owner, every role with EXECUTE (PostgreSQL always lists
// the owner), the pinned search_path, and the workspace rule. A function that is not in this table, or differs from it, fails CI. It is the table
// data-model 01 3.0.3 must list.
var definerTable = []struct{ sig, owner, grantees, path, rule string }{
	{"app.set_context(uuid,uuid,text,text,uuid,boolean)", "draqen_definer", "draqen_app,draqen_definer,draqen_worker", "pg_catalog", "sets the context GUCs for p_ws (the nil workspace is refused)"},
	{"audit.write(text,text,text,text,uuid,jsonb)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, audit", "writes an unsealed row for the context workspace"},
	{"audit.write(text,text,text,text,uuid,jsonb,uuid,text,text,inet,text,jsonb,jsonb)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, audit", "writes an unsealed row and its personal payload for the context workspace (U69); the id is an idempotency key scoped to that workspace"},
	{"ops.next_sync_id(integer)", "draqen_definer", "draqen_app,draqen_definer,draqen_worker", "pg_catalog, ops", "allocates for the context workspace"},
	{"ops.system_job_payload(uuid,text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog", "payload of a running job with workspace NULL and the caller's lock token"},
	{"ops.claim_job_by_id(uuid,text,timestamp with time zone,timestamp with time zone)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "claims the ONE job of the id for the caller (the workspace is the row's, never an argument); the payload only with the outcome claimed"},
	{"ops.system_outbox_envelope(uuid,timestamp with time zone)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "envelope of an instance row (workspace NULL) only"},
	{"ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "the one bucket (workspace, kind, id, dimension); a key of another workspace is refused (23505)"},
	{"ops.limiter_read_bucket(uuid,text,text,text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "the one bucket (workspace, kind, id, dimension); a key of another workspace returns no row"},
	{"ops.read_outbox_envelope(uuid,timestamp with time zone)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "envelope and topics of the row whose workspace is the context workspace; no context: 42501"},
	{"ops.claim_consumer_inbox(text,uuid)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "claims for the context workspace; no context: 42501"},
	{"ops.raise_partition_default_used(text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "writes the instance event system.partition_default_used for one table from its partition_gate row, once per table and day; no workspace, no caller-supplied count"},
	{"ops.partition_default_guard()", "draqen_definer", "draqen_definer", "pg_catalog, pg_temp", "trigger on the DEFAULT partitions: counts their rows in partition_gate, refuses inserts while blocked; no argument, no workspace"},
	{"ops.limiter_merge(uuid,jsonb)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "merges the buckets of ONE batch of the context workspace (items of another workspace: 42501, nothing written); no context: 42501"},
	{"config.branding_public(uuid)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "effective public branding projection of the context workspace (workspace attribute, else instance row); 7 keys, no email templates; other workspace or no context: 42501"},
	{"config.list_blueprints()", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "built-in (instance) blueprints and those of the context workspace, identity columns only; no context: 42501"},
	{"config.resolve_custom_domain(text)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "the workspace and purpose of the ACTIVE custom domain of one host (before the tenant is known); reads four columns of active rows only, no other tenant data"},
	{"issues.reassign_user(uuid,uuid,uuid,integer)", "draqen_definer", "draqen_app,draqen_definer", "pg_catalog, pg_temp", "rewrites the user references of domain 02 (8c) in the context workspace only (any other workspace argument: 42501); no workspace-crossing read, one user pair per call"},
	{"planning.claim_due_view_subscriptions(integer)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant claim of due view subscriptions: (workspace_id, id) only, lease on next_check_at"},
	{"planning.claim_due_schedules(integer)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant claim of due dashboard report schedules: (workspace_id, id) only, lease on next_run_at"},
	{"planning.claim_idle_rooms(integer,integer,text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant claim of idle document rooms: (workspace_id, document_id) only, lease columns"},
	{"planning.claim_due_kb_publications(integer)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant read-only scan of KB articles whose scheduled publication is due: (workspace_id, id) only"},
	{"doc.purge_expired_collab_tickets()", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "deletes the expired rows of collab_tickets_used: no argument, no tenant data, returns the count"},
	{"sla.claim_due_sla(integer)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant claim of running SLA timers that are due: (workspace_id, id) only, lease on next_check_at"},
	{"desk.claim_due_csat(integer)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "cross-tenant claim of CSAT surveys that are due: (workspace_id, id) only, lease on lease_until"},
	{"desk.resolve_csat_token(bytea)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "pre-tenant resolution of a survey link by the hash of its token: (workspace_id, survey_id) only"},
	{"email.resolve_inbound_address(text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "pre-tenant resolution of an inbound mail address: ids of an enabled address only"},
	{"email.resolve_email_provider_message(text,text)", "draqen_definer", "draqen_definer,draqen_system", "pg_catalog, pg_temp", "pre-tenant resolution of a provider message id for bounce and complaint webhooks: (workspace_id, email_message_id) only"},
	{"billing.seat_ledger_begin(uuid,text)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "takes the workspace lock of the seat ledger and reads the key and head of the context workspace; other workspace or no context: 42501"},
	{"billing.seat_ledger_append(uuid,uuid,uuid,text,text,timestamp with time zone,uuid,text,bigint,bigint,text,bigint,text,bigint,date,date,text,uuid)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "appends ONE seat ledger row for the context workspace under the ledger lock; head and seats_after are checked inside; other workspace or no context: 42501"},
	{"billing.seat_ledger_by_key(uuid,text)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "reads one ledger row by idempotency key in the context workspace; other workspace or no context: 42501"},
	{"billing.seat_ledger_head(uuid)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "reads the newest ledger row of the context workspace; other workspace or no context: 42501"},
	{"billing.seat_peak_between(uuid,timestamp with time zone,timestamp with time zone)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "largest seats_after of the seat rows of the context workspace in a window; other workspace or no context: 42501"},
	{"billing.seat_snapshot_put(uuid,date,integer,integer,integer,integer,integer,bigint,bigint,text,jsonb,boolean)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "upserts the seat snapshot of one day of the context workspace; keeps the greater peak unless the policy changed; other workspace or no context: 42501"},
	{"billing.seat_snapshots_between(uuid,date,date)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "reads the snapshots of the context workspace in a day range; other workspace or no context: 42501"},
	{"billing.seat_trueup_settle(uuid,text,text,text)", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "moves ONE pending true-up row of the context workspace to applied or skipped, once; other workspace or no context: 42501"},
	{"customers.issue_counts(uuid,uuid[])", "draqen_definer", "draqen_definer,draqen_worker", "pg_catalog, pg_temp", "open and breached open issue counts per customer of the context workspace, security-level issues included, read only; other workspace or no context: 42501"},
}

func TestDefinerInventoryIsComplete(t *testing.T) {
	e := setup(t)
	got := column(t, e, `SELECT replace(p.oid::regprocedure::text, ', ', ',') || '|' || p.proowner::regrole::text || '|' ||
	  coalesce((SELECT string_agg(DISTINCT x.grantee::regrole::text, ',' ORDER BY x.grantee::regrole::text) FROM aclexplode(p.proacl) x), 'NO ACL') || '|' ||
	  coalesce(array_to_string(p.proconfig, ';'), 'NO CONFIG')
	  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema')`)
	var want []string
	var md strings.Builder
	for _, d := range definerTable {
		want = append(want, d.sig+"|"+d.owner+"|"+d.grantees+"|search_path="+d.path)
		md.WriteString("| `" + d.sig + "` | " + d.owner + " | " + strings.ReplaceAll(d.grantees, ",", ", ") + " | " + d.rule + " | " + d.path + " |\n")
	}
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("INVENTORY MISMATCH: the SECURITY DEFINER functions of the database differ from the pinned inventory (signature, owner, EXECUTE set, search_path). An uninventoried or changed definer function must be reviewed, added to definerTable and to data-model/01 3.0.3 (docs commit 03e98b0 holds the current rows).\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	t.Logf("inventory for data-model 01 3.0.3:\n%s", md.String())
}
