//go:build dbtest

package security

import (
	"context"
	"fmt"
)

const gucName = "app.workspace_id"

// structure is the secondary check of one tenant table: ENABLE and FORCE, and a conservative policy model. A permissive policy (the
// restrictive ones only narrow access) must carry, in every expression PostgreSQL evaluates for its command, exactly the reviewed
// tenant predicate (canonPredicate), and UPDATE and ALL policies must state the check explicitly. An expression the model cannot prove
// (any OR, any extra condition) fails and needs a reviewed policyAllow entry; the behavioural probes sample row shapes and cannot prove it.
func (t table) structure() []string {
	var f []string
	if !t.RLS {
		f = append(f, t.full()+": row level security is not enabled")
	}
	if !t.Force {
		f = append(f, t.full()+": FORCE ROW LEVEL SECURITY is missing")
	}
	if len(t.Policies) == 0 && !t.Part {
		f = append(f, t.full()+": tenant table has no policy")
	}
	for _, p := range t.Policies {
		if !p.permissive || (t.listable() && reviewed("policyAllow", policyAllow, t.full()+"|"+p.cmd)) {
			continue
		}
		if p.cmd != "a" && p.qual != canonPredicate {
			f = append(f, t.full()+": policy USING does not test "+gucName+" with the reviewed predicate: "+p.qual)
		}
		if p.cmd != "r" && p.cmd != "d" && p.check == "" {
			f = append(f, t.full()+": policy has no WITH CHECK")
		} else if p.check != "" && p.check != canonPredicate {
			f = append(f, t.full()+": policy WITH CHECK does not test "+gucName+" with the reviewed predicate: "+p.check)
		}
	}
	return f
}

const fkSQL = `SELECT c.conrelid, c.confrelid, n.nspname || '.' || r.relname || '.' || c.conname,
 EXISTS (SELECT 1 FROM generate_subscripts(c.conkey, 1) i
  JOIN pg_attribute x ON x.attrelid = c.conrelid AND x.attnum = c.conkey[i] AND x.attname = 'workspace_id'
  JOIN pg_attribute y ON y.attrelid = c.confrelid AND y.attnum = c.confkey[i] AND y.attname = 'workspace_id')
FROM pg_constraint c JOIN pg_class r ON r.oid = c.conrelid JOIN pg_namespace n ON n.oid = r.relnamespace WHERE c.contype = 'f' AND c.conparentid = 0`

// fkFailures: a foreign key between two tenant tables must carry workspace_id on both sides (a workspace-scoped composite key), or the
// row of another tenant could be referenced, and the constraint error would tell it exists (testing-strategy: composite-FK isolation).
func fkFailures(ctx context.Context, e env, tabs []table) ([]string, error) {
	tenant := map[uint32]bool{}
	for _, t := range tabs {
		tenant[t.OID] = t.Tenant
	}
	rows, err := e.pool.Query(ctx, fkSQL)
	if err != nil {
		return nil, fmt.Errorf("foreign key query failed (%s)", state(err))
	}
	var f []string
	err = each(rows, func() error {
		var from, to uint32
		var name string
		var scoped bool
		if err := rows.Scan(&from, &to, &name, &scoped); err != nil {
			return err
		}
		if tenant[from] && tenant[to] && !scoped && !reviewed("fkAllow", fkAllow, name) {
			f = append(f, name+": foreign key between tenant tables is not workspace-scoped (workspace_id at the same position on both sides) and not in fkAllow")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("foreign key read failed (%s)", state(err))
	}
	return f, nil
}

const definerSQL = `SELECT p.oid::regprocedure::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
 AND has_function_privilege(p.oid, 'EXECUTE') AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')`

const viewSQL = `SELECT n.nspname, c.relname, c.relkind::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%' AND (c.relkind IN ('m', 'f')
 OR (c.relkind = 'v' AND NOT coalesce('security_invoker=true' = ANY (c.reloptions), false))) AND has_any_column_privilege(c.oid, 'SELECT')`

// inventoryFailures lists what crosses the trust boundary without going through a table policy: SECURITY DEFINER functions the app role
// can run, and views that run with the owner's rights (no security_invoker), materialized and foreign tables. Each must be reviewed.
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
		if !reviewed("definerAllow", definerAllow, n) {
			f = append(f, n+": SECURITY DEFINER function executable by the app role is not in definerAllow")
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
		if name := ident(s) + "." + ident(n); !reviewed("viewAllow", viewAllow, name) {
			f = append(f, name+": relation of kind "+k+" runs with its owner's rights and is not in viewAllow")
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("view inventory read failed (%s)", state(err))
	}
	return f, nil
}
