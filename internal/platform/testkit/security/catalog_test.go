//go:build dbtest

package security

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

type policy struct {
	cmd, qual string
	hasCheck  bool
}

type table struct {
	Schema, Name, Parent, Bound, KeyDef string
	Part, Parted, Tenant                bool
	RLS, Force                          bool
	Sel, Ins, Upd, Del                  bool
	Policies                            []policy
	key                                 string
}

func (t table) q() string    { return pgx.Identifier{t.Schema, t.Name}.Sanitize() }
func (t table) full() string { return t.Schema + "." + t.Name }

const catalogSQL = `SELECT n.nspname, c.relname, c.relkind = 'p', i.inhrelid IS NOT NULL, coalesce(pn.nspname || '.' || p.relname, ''),
 coalesce(pg_get_expr(c.relpartbound, c.oid), ''), coalesce(pg_get_partkeydef(c.oid), ''), c.relrowsecurity, c.relforcerowsecurity,
 EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'workspace_id' AND a.attnum > 0 AND NOT a.attisdropped),
 has_any_column_privilege(c.oid, 'SELECT'), has_any_column_privilege(c.oid, 'INSERT'), has_any_column_privilege(c.oid, 'UPDATE'),
 has_table_privilege(c.oid, 'DELETE')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
LEFT JOIN pg_class p ON p.oid = i.inhparent LEFT JOIN pg_namespace pn ON pn.oid = p.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%' ORDER BY 1, 2`

const policySQL = `SELECT schemaname || '.' || tablename, cmd, coalesce(qual, ''), with_check IS NOT NULL FROM pg_policies`

var keyRe = regexp.MustCompile(`\(([a-z_0-9]+)`)

// loadCatalog reads every ordinary and partitioned relation outside the system schemas through the pool under test.
func loadCatalog(ctx context.Context, e env) ([]table, error) {
	rows, err := e.pool.Query(ctx, catalogSQL)
	if err != nil {
		return nil, fmt.Errorf("catalog query failed (%s)", state(err))
	}
	byName := map[string]*table{}
	var order []string
	for rows.Next() {
		var t table
		if err := rows.Scan(&t.Schema, &t.Name, &t.Parted, &t.Part, &t.Parent, &t.Bound, &t.KeyDef, &t.RLS, &t.Force, &t.Tenant,
			&t.Sel, &t.Ins, &t.Upd, &t.Del); err != nil {
			return nil, fmt.Errorf("catalog scan failed")
		}
		byName[t.full()] = &t
		order = append(order, t.full())
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, fmt.Errorf("catalog read failed (%s)", state(rows.Err()))
	}
	pr, err := e.pool.Query(ctx, policySQL)
	if err != nil {
		return nil, fmt.Errorf("policy query failed (%s)", state(err))
	}
	for pr.Next() {
		var n string
		var p policy
		if err := pr.Scan(&n, &p.cmd, &p.qual, &p.hasCheck); err != nil {
			return nil, fmt.Errorf("policy scan failed")
		}
		if t := byName[n]; t != nil {
			t.Policies = append(t.Policies, p)
		}
	}
	pr.Close()
	out := make([]table, 0, len(order))
	for _, n := range order {
		t := byName[n]
		root := t
		for root.Part && byName[root.Parent] != nil {
			root = byName[root.Parent]
		}
		if m := keyRe.FindStringSubmatch(root.KeyDef); m != nil {
			t.key = m[1]
		}
		out = append(out, *t)
	}
	return out, nil
}

// tsFor is a timestamp literal that routes into the partition (the default partition gets a date outside every range).
func (t table) tsFor() string {
	if m := regexp.MustCompile(`FROM \('([^']+)'\)`).FindStringSubmatch(t.Bound); m != nil {
		return m[1]
	}
	return "2000-01-01 00:00:00+00"
}

// structure checks the catalog rules of one tenant table: ENABLE and FORCE, and an explicit USING and WITH CHECK on app.workspace_id.
// A partition may carry no policy (deny by default); one that carries a policy is held to the same rule.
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
		if !strings.Contains(p.qual, "app.workspace_id") {
			f = append(f, t.full()+": policy USING does not test app.workspace_id")
		}
		if (p.cmd == "ALL" || p.cmd == "INSERT" || p.cmd == "UPDATE") && !p.hasCheck {
			f = append(f, t.full()+": policy has no WITH CHECK")
		}
	}
	return f
}
