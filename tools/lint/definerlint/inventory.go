package main

// entry is one row of the definer inventory (data-model/01 3.0.3). Sig is the exact identity (schema.name(argument types)) the contract
// fixes; an empty Sig is a row whose argument types the contract does not fix yet, and no function can match it (it is reported until the
// owner approves a signature). Shipped marks a function a migration already defines. PRE marks a function that runs before the tenant
// is known. WSArg, when set, is the reason a function may take the workspace as an argument although it is not PRE.
type entry struct {
	Name, Sig string
	Shipped   bool
	PRE       bool
	WSArg     string
	Grantees  []string
}

const (
	app, worker, system = "draqen_app", "draqen_worker", "draqen_system"
	authn, public       = "draqen_authn", "draqen_public"
	instance            = "draqen_instance"
)

func g(r ...string) []string { return r }

// inventory is the one list of this lint. The security suite pins the same built functions in internal/platform/testkit/security
// (definerAllow); TestInventoryMatchesSecuritySuite compares both, so a function added to one and not the other fails.
var inventory = append(builtInventory(), plannedInventory()...)

func builtInventory() []entry {
	return []entry{
		{Name: "app.set_context", Shipped: true, Sig: "app.set_context(uuid,uuid,text,text,uuid,boolean)", WSArg: "sets the context GUCs, so it must receive the workspace", Grantees: g(app, worker)},
		{Name: "audit.write", Shipped: true, Sig: "audit.write(text,text,text,text,uuid,jsonb)", Grantees: g(app, worker)},
		{Name: "audit.write", Shipped: true, Sig: "audit.write(text,text,text,text,uuid,jsonb,uuid,text,text,inet,text,jsonb,jsonb)", Grantees: g(app)},
		{Name: "ops.next_sync_id", Shipped: true, Sig: "ops.next_sync_id(integer)", Grantees: g(app, worker)},
		{Name: "ops.system_job_payload", Shipped: true, Sig: "ops.system_job_payload(uuid,text)", Grantees: g(system)},
		{Name: "ops.claim_job_by_id", Shipped: true, Sig: "ops.claim_job_by_id(uuid,text,timestamp with time zone,timestamp with time zone)", Grantees: g(system)},
		{Name: "ops.system_outbox_envelope", Shipped: true, Sig: "ops.system_outbox_envelope(uuid,timestamp with time zone)", Grantees: g(system)},
		{Name: "ops.limiter_merge_bucket", Shipped: true, Sig: "ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)",
			WSArg: "instance-level limiter key (workspace, kind, id, dimension), system role only", Grantees: g(system)},
		{Name: "ops.limiter_read_bucket", Shipped: true, Sig: "ops.limiter_read_bucket(uuid,text,text,text)",
			WSArg: "instance-level limiter key (workspace, kind, id, dimension), system role only", Grantees: g(system)},
		{Name: "ops.read_outbox_envelope", Shipped: true, Sig: "ops.read_outbox_envelope(uuid,timestamp with time zone)", Grantees: g(app)},
		{Name: "ops.claim_consumer_inbox", Shipped: true, Sig: "ops.claim_consumer_inbox(text,uuid)", Grantees: g(app)},
		{Name: "ops.partition_default_guard", Shipped: true, Sig: "ops.partition_default_guard()", Grantees: g("draqen_definer")},
		{Name: "ops.raise_partition_default_used", Shipped: true, Sig: "ops.raise_partition_default_used(text)", Grantees: g(system)},
		{Name: "ops.limiter_merge", Shipped: true, Sig: "ops.limiter_merge(uuid,jsonb)", Grantees: g(app)},
		{Name: "config.branding_public", Shipped: true, Sig: "config.branding_public(uuid)", WSArg: "data-model 03 3.24 fixes the workspace as the argument; it answers for the context workspace only (42501 otherwise)", Grantees: g(app)},
		{Name: "config.list_blueprints", Shipped: true, Sig: "config.list_blueprints()", Grantees: g(app)},
		{Name: "config.resolve_custom_domain", Shipped: true, Sig: "config.resolve_custom_domain(text)", PRE: true, Grantees: g(app)},
		{Name: "issues.reassign_user", Shipped: true, Sig: "issues.reassign_user(uuid,uuid,uuid,integer)", WSArg: "rewrites the user references of ONE workspace for the placeholder merge (01 section 11); the argument must equal the context workspace", Grantees: g(app)},
		{Name: "planning.claim_due_view_subscriptions", Shipped: true, Sig: "planning.claim_due_view_subscriptions(integer)", Grantees: g(system)},
		{Name: "planning.claim_due_schedules", Shipped: true, Sig: "planning.claim_due_schedules(integer)", Grantees: g(system)},
		{Name: "planning.claim_idle_rooms", Shipped: true, Sig: "planning.claim_idle_rooms(integer,integer,text)", Grantees: g(system)},
		{Name: "planning.claim_due_kb_publications", Shipped: true, Sig: "planning.claim_due_kb_publications(integer)", Grantees: g(system)},
		{Name: "doc.purge_expired_collab_tickets", Shipped: true, Sig: "doc.purge_expired_collab_tickets()", Grantees: g(system)},
		{Name: "sla.claim_due_sla", Shipped: true, Sig: "sla.claim_due_sla(integer)", Grantees: g(system)},
		{Name: "desk.claim_due_csat", Shipped: true, Sig: "desk.claim_due_csat(integer)", Grantees: g(system)},
		{Name: "desk.resolve_csat_token", Shipped: true, Sig: "desk.resolve_csat_token(bytea)", PRE: true, Grantees: g(system)},
		{Name: "email.resolve_inbound_address", Shipped: true, Sig: "email.resolve_inbound_address(text)", PRE: true, Grantees: g(system)},
		{Name: "email.resolve_email_provider_message", Shipped: true, Sig: "email.resolve_email_provider_message(text,text)", PRE: true, Grantees: g(system)},
		{Name: "billing.seat_ledger_begin", Shipped: true, Sig: "billing.seat_ledger_begin(uuid,text)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_ledger_append", Shipped: true, Sig: "billing.seat_ledger_append(uuid,uuid,uuid,text,text,timestamp with time zone,uuid,text,bigint,bigint,text,bigint,text,bigint,date,date,text,uuid)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_ledger_by_key", Shipped: true, Sig: "billing.seat_ledger_by_key(uuid,text)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_ledger_head", Shipped: true, Sig: "billing.seat_ledger_head(uuid)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_peak_between", Shipped: true, Sig: "billing.seat_peak_between(uuid,timestamp with time zone,timestamp with time zone)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_snapshot_put", Shipped: true, Sig: "billing.seat_snapshot_put(uuid,date,integer,integer,integer,integer,integer,bigint,bigint,text,jsonb,boolean)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_snapshots_between", Shipped: true, Sig: "billing.seat_snapshots_between(uuid,date,date)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "billing.seat_trueup_settle", Shipped: true, Sig: "billing.seat_trueup_settle(uuid,text,text,text)", WSArg: "F25-U05-pg (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
		{Name: "customers.issue_counts", Shipped: true, Sig: "customers.issue_counts(uuid,uuid[])", WSArg: "QD-14 (B96): the workspace argument must equal the context workspace (42501 otherwise)", Grantees: g(worker)},
	}
}

func plannedInventory() []entry {
	return []entry{
		{Name: "auth.resolve_realm", Sig: "auth.resolve_realm(text,text,uuid)", PRE: true, Grantees: g(authn)},
		{Name: "authn.lookup_api_key", Sig: "authn.lookup_api_key(bytea)", PRE: true, Grantees: g(authn)},
		{Name: "authn.lookup_realm", Sig: "authn.lookup_realm(text,text)", PRE: true, Grantees: g(authn)},
		{Name: "auth.redeem_refresh", PRE: true, Grantees: g(authn)},
		{Name: "auth.redeem_invitation", PRE: true, Grantees: g(app)},
		{Name: "auth.redeem_voucher_by_id", Grantees: g(app)},
		{Name: "identity.list_workspaces_by_id", PRE: true, Grantees: g(app)},
		{Name: "identity.bootstrap_workspace", PRE: true, Grantees: g(app)},
		{Name: "identity.create_organization", PRE: true, Grantees: g(app)},
		{Name: "auth.resolve_share", Sig: "auth.resolve_share(bytea)", PRE: true, Grantees: g(public)},
		{Name: "auth.touch_share", Sig: "auth.touch_share(uuid)", PRE: true, Grantees: g(public)},
		{Name: "auth.resolve_kb_site", Sig: "auth.resolve_kb_site(text)", PRE: true, Grantees: g(public)},
		{Name: "auth.kb_record_event", PRE: true, Grantees: g(public)},
		{Name: "auth.kb_record_feedback", PRE: true, Grantees: g(public)},
		{Name: "control.set_placement", Grantees: g(instance)},
		{Name: "ops.read_outbox_by_id", Grantees: g(app)},
		{Name: "support.request_grant_by_id", Grantees: g(instance, "draqen_support_access")},
		{Name: "support.revoke_grant_by_id", Grantees: g(instance, "draqen_support_access")},
		{Name: "support.use_grant_by_id", Grantees: g(instance, "draqen_support_access")},
	}
}

// find returns the row whose signature the function has; failing that, the row of that name without a pinned signature (reported by
// checkFns); a pinned row of the same name with other argument types is not a match.
func find(name, sig string) *entry {
	var byName *entry
	for i := range inventory {
		e := &inventory[i]
		if e.Sig == sig {
			return e
		}
		if e.Sig == "" && e.Name == name {
			byName = e
		}
	}
	return byName
}

func (e *entry) allows(role string) bool {
	for _, r := range e.Grantees {
		if r == role {
			return true
		}
	}
	return false
}
