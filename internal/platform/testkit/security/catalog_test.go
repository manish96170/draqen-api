//go:build dbtest

package security

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// policy is one pg_policy row. app: the policy applies to the role the suite runs as (PUBLIC or a role it is a member of); roles is the
// TO list as printed (PUBLIC, or role names).
type policy struct {
	name, cmd, qual, check, roles string
	permissive, app               bool
}

type table struct {
	OID, ParentOID              uint32
	Schema, Name, Bound, KeyDef string
	Part, Parted, Tenant        bool
	RLS, Force                  bool
	Sel, Ins, Upd, Del, Trunc   bool
	Policies                    []policy
	key                         string
	Contracted                  bool // the recorded migration phase of the whole schema (the same for every table), see contractRecorded
}

var plainIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

func ident(s string) string {
	if plainIdent.MatchString(s) {
		return s
	}
	return pgx.Identifier{s}.Sanitize()
}

func (t table) q() string { return pgx.Identifier{t.Schema, t.Name}.Sanitize() }

// full is the display and allow-list name; a dotted or quoted name is never matched by an allow-list key (the join is ambiguous).
func (t table) full() string { return ident(t.Schema) + "." + ident(t.Name) }

func (t table) listable() bool { return !strings.ContainsAny(t.Schema+t.Name, `."`) }

const catalogSQL = `SELECT c.oid, n.nspname, c.relname, c.relkind = 'p', coalesce(i.inhparent, 0), coalesce(pg_get_expr(c.relpartbound, c.oid), ''),
 coalesce(pg_get_partkeydef(c.oid), ''), c.relrowsecurity, c.relforcerowsecurity,
 EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'workspace_id' AND a.attnum > 0 AND NOT a.attisdropped),
 has_any_column_privilege(c.oid, 'SELECT'), has_any_column_privilege(c.oid, 'INSERT'), has_any_column_privilege(c.oid, 'UPDATE'),
 has_table_privilege(c.oid, 'DELETE'), has_table_privilege(c.oid, 'TRUNCATE')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%' ORDER BY 2, 3, 1`

const policySQL = `SELECT polrelid, polname::text, polcmd::text, polpermissive, coalesce(pg_get_expr(polqual, polrelid), ''),
 coalesce(pg_get_expr(polwithcheck, polrelid), ''),
 coalesce((SELECT string_agg(CASE WHEN r = 0 THEN 'PUBLIC' ELSE r::regrole::text END, ',' ORDER BY r) FROM unnest(polroles) r), ''),
 coalesce((SELECT bool_or(CASE WHEN r = 0 THEN true ELSE pg_has_role(current_user, r, 'USAGE') END) FROM unnest(polroles) r), false)
 FROM pg_policy ORDER BY polrelid, polname`

var keyRe = regexp.MustCompile(`\(([a-z_0-9]+)`)

// each runs fn per row and reports a cursor error after the loop, so a stream that breaks halfway is an error and never "no more rows".
func each(rows pgx.Rows, fn func() error) error {
	defer rows.Close()
	for rows.Next() {
		if err := fn(); err != nil {
			return err
		}
	}
	return rows.Err()
}

// loadCatalog reads every ordinary and partitioned relation outside the system schemas through the pool under test, keyed by OID.
func loadCatalog(ctx context.Context, e env) ([]table, error) {
	rows, err := e.pool.Query(ctx, catalogSQL)
	if err != nil {
		return nil, fmt.Errorf("catalog query failed (%s)", state(err))
	}
	var tabs []*table
	byOID := map[uint32]*table{}
	if err := each(rows, func() error {
		var t table
		if err := rows.Scan(&t.OID, &t.Schema, &t.Name, &t.Parted, &t.ParentOID, &t.Bound, &t.KeyDef, &t.RLS, &t.Force, &t.Tenant,
			&t.Sel, &t.Ins, &t.Upd, &t.Del, &t.Trunc); err != nil {
			return err
		}
		t.Part = t.ParentOID != 0
		tabs, byOID[t.OID] = append(tabs, &t), &t
		return nil
	}); err != nil {
		return nil, fmt.Errorf("catalog read failed (%s)", state(err))
	}
	pr, err := e.pool.Query(ctx, policySQL)
	if err != nil {
		return nil, fmt.Errorf("policy query failed (%s)", state(err))
	}
	if err := each(pr, func() error {
		var oid uint32
		var p policy
		if err := pr.Scan(&oid, &p.name, &p.cmd, &p.permissive, &p.qual, &p.check, &p.roles, &p.app); err != nil {
			return err
		}
		if t := byOID[oid]; t != nil {
			t.Policies = append(t.Policies, p)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("policy read failed (%s)", state(err))
	}
	contracted, err := contractRecorded(e, contractVersion)
	if err != nil {
		return nil, err
	}
	out := make([]table, 0, len(tabs))
	for _, t := range tabs {
		t.Contracted = contracted
		root := t
		for root.Part && byOID[root.ParentOID] != nil {
			root = byOID[root.ParentOID]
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
