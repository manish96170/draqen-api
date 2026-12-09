//go:build dbtest

package security

import (
	"context"
	"fmt"
)

// definerAllow is the pinned SECURITY DEFINER inventory of tests/roles (definerTable, data-model 01 3.0.3); viewAllow the two views that run with
// the rights of the constrained definer. The value is the reason, the approvals hold the owner, expiry, the pinned owner|EXECUTE|search_path.
var definerAllow = map[string]string{
	"app.set_context(uuid,uuid,text,text,uuid,boolean)":                                                "sets the context GUCs for the caller's workspace",
	"audit.write(text,text,text,text,uuid,jsonb)":                                                      "app write path of the audit log (context workspace)",
	"audit.write(text,text,text,text,uuid,jsonb,uuid,text,text,inet,text,jsonb,jsonb)":                 "app write path of the audit log with the personal payload (context workspace, U69)",
	"ops.next_sync_id(integer)":                                                                        "app allocation of the sync id (context workspace)",
	"ops.system_job_payload(uuid,text)":                                                                "system role only: payload of a running instance job",
	"ops.claim_job_by_id(uuid,text,timestamp with time zone,timestamp with time zone)":                 "system role only: claim of one job by id (SQS pointer runner), payload to the claimant",
	"ops.system_outbox_envelope(uuid,timestamp with time zone)":                                        "system role only: envelope of an instance outbox row",
	"ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)": "system role only: the one limiter bucket",
	"ops.limiter_read_bucket(uuid,text,text,text)":                                                     "system role only: the one limiter bucket, read",
	"ops.read_outbox_envelope(uuid,timestamp with time zone)":                                          "app read of the envelope of the context workspace",
	"ops.claim_consumer_inbox(text,uuid)":                                                              "app inbox claim for the context workspace",
	"ops.limiter_merge(uuid,jsonb)":                                                                    "app limiter merge of one batch of the context workspace",
	"ops.partition_default_guard()":                                                                    "trigger of the DEFAULT partitions: counts their rows in partition_gate, no argument",
}

var viewAllow = map[string]string{
	"public.feature_flags_effective": "effective flags of the context workspace plus instance defaults, owned by the constrained definer",
	"public.instance_config_public":  "the public non-secret instance configuration, owned by the constrained definer",
}

const definerSQL = `SELECT p.oid::regprocedure::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
 AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')`

const viewSQL = `SELECT n.nspname, c.relname, c.relkind::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%' AND (c.relkind IN ('m', 'f')
 OR (c.relkind = 'v' AND NOT coalesce('security_invoker=true' = ANY (c.reloptions), false))) AND has_any_column_privilege(c.oid, 'SELECT')`

// inventoryFailures lists what crosses the trust boundary without going through a table policy: every SECURITY DEFINER function of the
// database (whoever may run it), and the views that run with the owner's rights (no security_invoker), materialized and foreign tables
// the app role can read. Each must be in the pinned allow-list.
func inventoryFailures(ctx context.Context, e env) ([]string, error) {
	var f []string
	rows, err := e.pool.Query(ctx, definerSQL)
	if err != nil {
		return nil, fmt.Errorf("function inventory failed (%s)", state(err))
	}
	if err := each(rows, func() error {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		if !reviewed("definerAllow", n, definerAllow[n]) {
			f = append(f, n+": SECURITY DEFINER function is not in definerAllow (the pinned inventory of tests/roles)")
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("function inventory read failed (%s)", state(err))
	}
	vr, err := e.pool.Query(ctx, viewSQL)
	if err != nil {
		return nil, fmt.Errorf("view inventory failed (%s)", state(err))
	}
	if err := each(vr, func() error {
		var s, n, k string
		if err := vr.Scan(&s, &n, &k); err != nil {
			return err
		}
		if name := ident(s) + "." + ident(n); !reviewed("viewAllow", name, viewAllow[name]) {
			f = append(f, name+": relation of kind "+k+" runs with its owner's rights and is not in viewAllow")
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("view inventory read failed (%s)", state(err))
	}
	return f, nil
}
