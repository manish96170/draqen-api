//go:build dbtest

package security

import (
	"context"
	"fmt"
)

// definerAllow is the pinned SECURITY DEFINER inventory of tests/roles (definerTable, data-model 01 3.0.3); viewAllow the views that run with
// the rights of the constrained definer. The value is the reason, the approvals hold the owner, expiry and the pinned definerPins
// (owner|EXECUTE|search_path). The rows live in inventory_<module>_test.go, one file per module.
var (
	definerAllow = map[string]string{}
	definerPins  = map[string]string{}
	viewAllow    = map[string]string{}
)

// addDefiner and addViews are called by the inventory_<module>_test.go files while the package variables are initialised.
func addDefiner(reasons, pins map[string]string) bool {
	for k, v := range reasons {
		definerAllow[k] = v
	}
	for k, v := range pins {
		definerPins[k] = v
	}
	return true
}

func addViews(m map[string]string) bool {
	for k, v := range m {
		viewAllow[k] = v
	}
	return true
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
