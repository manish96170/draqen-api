//go:build dbtest

package security

// approvals: key "list:entry". Owner and expiry of every entry; the removal test is what makes the entry fail the run once its reason
// no longer holds. The exemptions here were approved by the owner (DECISIONS-ANSWERED W1B6-5: reviewed policies remain the default).
const (
	secOwner = "security-reviewers"
	f00      = "F00"
	review   = "2027-06-30"
)

var approvals = map[string]approval{}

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
	for k := range seedPlans {
		exp := review
		if k == "public.rate_limit_buckets" {
			exp = untilU97
		}
		approvals["seedPlan:"+k] = approval{f00, exp, "", appCannotWrite(k)}
	}
	approvals["tenantishCol:public.licenses|customer"] = approval{f00, review, "", noAppAccess("public.licenses")}
	approvals["inertPolicy:public.rate_limit_buckets|system_buckets"] = approval{f00, untilU97, "", inertSystemPolicy("public.rate_limit_buckets", "system_buckets")}
	for sig, pinned := range definerPins {
		approvals["definerAllow:"+sig] = approval{f00, review, pinned, pinnedDefiner(sig)}
	}
	for v := range viewAllow {
		approvals["viewAllow:"+v] = approval{f00, review, "", constrainedView(v)}
	}
}

// U97 (the Postgres store of the rate limiter) ends the rate_limit_buckets exemptions; the date is the hard fallback.
const untilU97 = "2027-03-31"

var events = map[string]event{
	"inertPolicy:public.rate_limit_buckets|system_buckets": {"F00-U97 lands", pgLimiterLanded},
	"seedPlan:public.rate_limit_buckets":                   {"F00-U97 lands", pgLimiterLanded},
}

// registryCols: the reviewed columns of the global registries.
var registryCols = map[string]string{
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
