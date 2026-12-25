//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
)

// The removal tests: each returns an error as soon as the reason of its entry no longer holds, which fails the run until the entry is
// removed (or the new situation is reviewed). They run against the live catalogue on every suite run.

// stillHolds is the removal test of a fixture entry that a self-test adds on purpose.
func stillHolds(context.Context, env, []table) error { return nil }

func find(tabs []table, name string) (table, error) {
	for _, t := range tabs {
		if t.full() == name {
			return t, nil
		}
	}
	return table{}, fmt.Errorf("%s no longer exists: remove the entry", name)
}

// plainRegistry: the relation is still a global table, with no tenant column, no RLS, no policy, and no write privilege for the app role.
func plainRegistry(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		switch {
		case err != nil:
			return err
		case t.Tenant:
			return fmt.Errorf("%s gained a workspace_id column: isolate it instead of exempting it", name)
		case t.RLS || len(t.Policies) > 0:
			return fmt.Errorf("%s gained row level security or a tenant policy: remove the exemption and let the suite test it", name)
		case t.Ins || t.Upd || t.Del || t.Trunc:
			return fmt.Errorf("%s: the app role gained a write privilege", name)
		}
		return nil
	}
}

// noAppAccess: the app role still has no privilege of any kind on the relation.
func noAppAccess(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		if err == nil && (t.Sel || t.Ins || t.Upd || t.Del || t.Trunc) {
			err = fmt.Errorf("%s: the app role gained a privilege", name)
		}
		return err
	}
}

// appCannotWrite: the app role still has no INSERT on the table, which is why it is seeded through the owner or a definer interface.
func appCannotWrite(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		if err == nil && t.Ins {
			err = fmt.Errorf("%s: the app role gained INSERT, so it must be seeded and attacked through the app role again", name)
		}
		return err
	}
}

const systemPrivSQL = `SELECT has_table_privilege('draqen_system', $1::regclass, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
 OR has_any_column_privilege('draqen_system', $1::regclass, 'SELECT,INSERT,UPDATE,REFERENCES')`

// inertSystemPolicy: the pinned policy TO draqen_system is inert only while draqen_system holds no privilege on the table, the app role
// holds none either (the table is reached through definer functions), and no policy other than the canonical PUBLIC one applies to the app.
func inertSystemPolicy(name, polName string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, tabs []table) error {
		t, err := find(tabs, name)
		if err != nil {
			return err
		}
		var sys bool
		if err := e.pool.QueryRow(ctx, systemPrivSQL, t.q()).Scan(&sys); err != nil {
			return fmt.Errorf("system privilege query failed (%s)", state(err))
		}
		var have, extra []string
		for _, p := range t.Policies {
			have = append(have, p.name)
			if p.app && !(p.permissive && p.cmd == "*" && p.qual == canonPredicate && p.check == canonPredicate) {
				extra = append(extra, p.name)
			}
		}
		switch {
		case !strings.Contains(","+strings.Join(have, ",")+",", ","+polName+","):
			return fmt.Errorf("policy %s is gone: remove the entry", polName)
		case sys:
			return fmt.Errorf("draqen_system gained a privilege on %s: the policy %s is no longer inert", name, polName)
		case t.Sel || t.Ins || t.Upd || t.Del || t.Trunc:
			return fmt.Errorf("the app role gained a privilege on %s", name)
		case len(extra) > 0:
			return fmt.Errorf("a tenant-facing policy appeared on %s: %v", name, extra)
		}
		return nil
	}
}

const definerPinSQL = `SELECT p.proowner::regrole::text || '|' || coalesce((SELECT string_agg(DISTINCT x.grantee::regrole::text, ',' ORDER BY x.grantee::regrole::text)
 FROM aclexplode(p.proacl) x), 'NO ACL') || '|' || coalesce(array_to_string(p.proconfig, ';'), 'NO CONFIG') FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
 WHERE n.nspname || '.' || p.proname || '(' || replace(oidvectortypes(p.proargtypes), ', ', ',') || ')' = $1`

// definerPinSQL resolves the function through the catalog, not through ::regprocedure: that cast needs USAGE on the schema, which the suite's role (draqen_app) does not hold on schema billing.

// pinnedDefiner: the function still exists with the owner, the exact EXECUTE set and the search_path of the inventory of tests/roles.
func pinnedDefiner(sig string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, _ []table) error {
		var got string
		if err := e.pool.QueryRow(ctx, definerPinSQL, sig).Scan(&got); err != nil {
			return fmt.Errorf("%s: %s: remove the entry if the function is gone", sig, state(err))
		}
		if want := approvals["definerAllow:"+sig].cols; got != want {
			return fmt.Errorf("%s changed: have %q, reviewed %q", sig, got, want)
		}
		return nil
	}
}

const viewPinSQL = `SELECT c.relkind::text, c.relowner::regrole::text, coalesce('security_barrier=true' = ANY (c.reloptions), false), r.rolsuper OR r.rolbypassrls
 FROM pg_class c JOIN pg_roles r ON r.oid = c.relowner WHERE c.oid = $1::regclass`

// constrainedView: the view is still owned by the constrained definer (no superuser, no BYPASSRLS) and is a security barrier.
func constrainedView(name string) func(context.Context, env, []table) error {
	return func(ctx context.Context, e env, _ []table) error {
		var kind, owner string
		var barrier, priv bool
		if err := e.pool.QueryRow(ctx, viewPinSQL, name).Scan(&kind, &owner, &barrier, &priv); err != nil {
			return fmt.Errorf("%s: %s: remove the entry if the view is gone", name, state(err))
		}
		if kind != "v" || owner != "draqen_definer" || !barrier || priv {
			return fmt.Errorf("%s: kind %s, owner %s, security_barrier %v, privileged owner %v", name, kind, owner, barrier, priv)
		}
		return nil
	}
}
