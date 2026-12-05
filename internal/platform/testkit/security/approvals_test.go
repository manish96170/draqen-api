//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// approvals: key "list:entry". Owner and expiry of every entry; the removal test is what makes the entry fail the run once its reason
// no longer holds. The exemptions here were approved by the owner (DECISIONS-ANSWERED W1B6-5: reviewed policies remain the default).
const (
	secOwner = "security-reviewers"
	f00      = "F00"
	review   = "2027-06-30"
)

var approvals = map[string]approval{}

// appWritableSeed: tables the app role can write, seeded by one reviewed statement because a generated INSERT cannot satisfy their foreign keys (F00-U112).
var appWritableSeed = map[string]bool{"public.managed_secrets": true, "public.managed_secret_versions": true, "public.glossary_entries": true}

func init() {
	reg := func(name, owner, cols string) {
		approvals["exempt:"+name] = approval{owner, review, cols, plainRegistry(name)}
	}
	reg("public.outbox_relay_state", secOwner, "lag_seconds:int4,last_relayed_at:timestamptz,last_relayed_ref:jsonb,leader_id:text,lease_until:timestamptz,paused:bool,relay_name:text,topics:_text")
	reg("public.partition_registry", secOwner, "archive_s3_key:text,class:text,created_at:timestamptz,detached_at:timestamptz,dropped_at:timestamptz,held_rows:int8,parent_table:text,partition_name:text,range_from:timestamptz,range_to:timestamptz,row_estimate:int8,size_bytes:int8,state:text")
	reg("platform.schema_migrations", secOwner, "applied_at:timestamptz,checksum:text,dirty:bool,duration_ms:int4,module:text,name:text,phase:text,release:text,version:int8")
	reg("platform.app_releases", secOwner, "deployed_at:timestamptz,git_sha:text,min_compatible_release:text,release:text")
	for _, n := range []string{"feature_registry", "plans", "plan_entitlements", "job_kinds", "instance_config", "licenses"} {
		reg("public."+n, f00, registryCols[n])
	}
	reg("public.setting_defs", f00, registryCols["setting_defs"])
	reg("public.vouchers", f00, registryCols["vouchers"])
	approvals["exempt:public.vouchers"] = approval{f00, review, registryCols["vouchers"], func(ctx context.Context, e env, tabs []table) error {
		if err := plainRegistry("public.vouchers")(ctx, e, tabs); err != nil {
			return err
		}
		return noAppAccess("public.vouchers")(ctx, e, tabs)
	}}
	for k := range seedPlans {
		approvals["seedPlan:"+k] = approval{f00, review, "", appCannotWrite(k)}
		if appWritableSeed[k] {
			approvals["seedPlan:"+k] = approval{f00, review, "", appWritableSeedCheck(k)}
		}
	}
	approvals["seedPlan:public.rate_limit_buckets"] = approval{f00, review, "", limiterOnly("public.rate_limit_buckets")}
	approvals["tenantishCol:public.licenses|customer"] = approval{f00, review, "", noAppAccess("public.licenses")}
	for sig, pinned := range definerPins {
		approvals["definerAllow:"+sig] = approval{f00, review, pinned, pinnedDefiner(sig)}
	}
	for v := range viewAllow {
		approvals["viewAllow:"+v] = approval{f00, review, "", constrainedView(v)}
	}
}

// limiterOnly: the owner-seeded limiter table stays reachable only through the two definer functions of #51: the app role cannot write it and
// draqen_system holds no privilege on it (the Postgres store of U97 calls ops.limiter_merge_bucket and ops.limiter_read_bucket).
func limiterOnly(name string) func(context.Context, env, []table) error {
	app := appCannotWrite(name)
	return func(ctx context.Context, e env, tabs []table) error {
		if err := app(ctx, e, tabs); err != nil {
			return err
		}
		t, err := find(tabs, name)
		if err != nil {
			return err
		}
		var sys bool
		if err := e.pool.QueryRow(ctx, systemPrivSQL, t.q()).Scan(&sys); err != nil {
			return fmt.Errorf("system privilege query failed (%s)", state(err))
		}
		if sys {
			return fmt.Errorf("draqen_system gained a privilege on %s: it may reach the table only through ops.limiter_merge_bucket and ops.limiter_read_bucket", name)
		}
		return nil
	}
}

// events names the machine-checked conditions that end an exemption before its date. U97 landed (the marker exists, see landed_test.go): the
// rate_limit_buckets exemptions are gone, the table's seed plan is a plain reviewed one and the inert system_buckets policy is dropped.
var events = map[string]event{}

// registryCols: the reviewed columns of the global registries.
var registryCols = map[string]string{
	"vouchers":          "active:bool,code:text,created_at:timestamptz,created_by_id:uuid,currency:text,duration_months:int4,id:uuid,kind:text,max_redemptions:int4,notes:text,plan_keys:_text,program:text,redeemed_count:int4,scope:text,updated_at:timestamptz,valid_from:timestamptz,valid_to:timestamptz,value:numeric,version:int4",
	"feature_registry":  "aliases:_text,category:text,default_value:jsonb,description:text,enforced_in:_text,key:text,kind:text,licensable:bool,lock_mode:text,owner_domain:text,unit:text",
	"instance_config":   "description:text,is_public:bool,is_secret:bool,key:text,source:text,updated_at:timestamptz,updated_by_id:uuid,value:jsonb,value_dek_wrapped:bytea,value_enc:bytea,value_kek_id:text,value_schema:jsonb,version:int4",
	"job_kinds":         "cadence:text,description:text,enabled:bool,event_kind:text,key:text,max_attempts:int2,owner_domain:text,queue:text,retention_key:text,run_mode:text,schedule_class:text,schedule_slot:text,supports_dry_run:bool,timeout_s:int4",
	"licenses":          "customer:text,id:uuid,installed_at:timestamptz,installed_by_id:uuid,instance_id:text,license_id:text,payload:jsonb,public_key_id:text,raw:text,signature:bytea,status:text,verified_at:timestamptz",
	"plan_entitlements": "feature_key:text,plan_key:text,value:jsonb",
	"setting_defs":      "affects_authz:bool,category:text,default_value:jsonb,deprecated_at:timestamptz,feature_key:text,inherit_group:text,instance_max:jsonb,is_sensitive:bool,json_schema:jsonb,key:text,lockable:bool,min_plan:text,scopes:_text,since_version:text,value_type:text,writer:text",
	"plans":             "description_i18n:jsonb,is_public:bool,key:text,name:text,rank:int2",
}

// definerPins: owner|EXECUTE grantees|search_path of the pinned inventory (tests/roles definerTable).
var definerPins = map[string]string{
	"app.set_context(uuid,uuid,text,text,uuid,boolean)":                                                "draqen_definer|draqen_app,draqen_definer,draqen_worker|search_path=pg_catalog",
	"audit.write(text,text,text,text,uuid,jsonb)":                                                      "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, audit",
	"ops.next_sync_id(integer)":                                                                        "draqen_definer|draqen_app,draqen_definer,draqen_worker|search_path=pg_catalog, ops",
	"ops.system_job_payload(uuid,text)":                                                                "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog",
	"ops.system_outbox_envelope(uuid,timestamp with time zone)":                                        "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.limiter_read_bucket(uuid,text,text,text)":                                                     "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.read_outbox_envelope(uuid,timestamp with time zone)":                                          "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
	"ops.claim_consumer_inbox(text,uuid)":                                                              "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
}

const fkCountSQL = `SELECT count(*) FROM pg_constraint WHERE conrelid = $1::regclass AND contype = 'f'`

// appWritableSeedCheck: the reason of a one-statement seed still holds (the app role writes the table and it still has a foreign key that a generated INSERT
// cannot satisfy), and the same statement aimed at another workspace than the context is refused by RLS.
func appWritableSeedCheck(name string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, tabs []table) error {
		t, err := find(tabs, name)
		if err != nil {
			return err
		}
		var fks int
		if err := e.pool.QueryRow(ctx, fkCountSQL, t.q()).Scan(&fks); err != nil {
			return fmt.Errorf("foreign key query failed (%s)", state(err))
		}
		if !t.Ins || fks == 0 {
			return fmt.Errorf("%s: the seed statement is no longer needed (app INSERT %v, %d foreign keys): seed it with generated INSERTs and remove the entry", name, t.Ins, fks)
		}
		foreign := strings.ReplaceAll(seedPlans[name].sql, "nullif(current_setting('app.workspace_id', true), '')::uuid", "'"+wsB+"'::uuid")
		if foreign == seedPlans[name].sql {
			return fmt.Errorf("%s: the seed statement no longer takes the workspace from the context, so the cross-tenant probe cannot be derived", name)
		}
		err = inTx(e.pool, wsA, false, func(ctx context.Context, tx pgx.Tx) error {
			var v any
			return tx.QueryRow(ctx, foreign).Scan(&v)
		})
		if state(err) != "42501" {
			return fmt.Errorf("%s: an INSERT for another workspace than the context was not refused by RLS (%s)", name, state(err))
		}
		return nil
	}
}
