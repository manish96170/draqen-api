package events

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// A policy expression is pinned when it is NULL (not part of the command), exactly the instance-row test, or a conjunction that starts with it.
// A restrictive policy narrows every permissive one, so a pinned restrictive policy is enough. p is the policy of the permissive branch, r of the
// restrictive one; both apply to the connected role (named, or PUBLIC).
const (
	appliesP = "(current_user::text = ANY (p.roles::text[]) OR 'public' = ANY (p.roles::text[]))"
	appliesR = "(current_user::text = ANY (r.roles::text[]) OR 'public' = ANY (r.roles::text[]))"
	pinQ     = "(p.qual IS NULL OR p.qual = '(workspace_id IS NULL)' OR p.qual LIKE '((workspace_id IS NULL) AND %')"
	pinC     = "(p.with_check IS NULL OR p.with_check = '(workspace_id IS NULL)' OR p.with_check LIKE '((workspace_id IS NULL) AND %')"
	pinRQ    = "(r.qual IS NULL OR r.qual = '(workspace_id IS NULL)' OR r.qual LIKE '((workspace_id IS NULL) AND %')"
	pinRC    = "(r.with_check IS NULL OR r.with_check = '(workspace_id IS NULL)' OR r.with_check LIKE '((workspace_id IS NULL) AND %')"
)

// The strict pins: the effective expression must exist and be exactly the instance-row test or start with it. PostgreSQL treats an omitted USING or WITH CHECK
// as TRUE, so NULL is never a pin. The check of a FOR ALL (or UPDATE) policy without WITH CHECK is its USING, which must then be the pin itself; a FOR INSERT
// policy has no USING and needs its WITH CHECK.
const (
	pinNull = "'(workspace_id IS NULL)'"
	pinAnd  = "'((workspace_id IS NULL) AND %'"
	xQual   = "r.qual"
	xInsert = "CASE WHEN r.cmd = 'INSERT' THEN r.with_check ELSE coalesce(r.with_check, r.qual) END"
	xCheck  = "coalesce(r.with_check, r.qual)"
	pinQual = "((" + xQual + ") = " + pinNull + " OR (" + xQual + ") LIKE " + pinAnd + ")"
	pinIns  = "((" + xInsert + ") = " + pinNull + " OR (" + xInsert + ") LIKE " + pinAnd + ")"
	pinChk  = "((" + xCheck + ") = " + pinNull + " OR (" + xCheck + ") LIKE " + pinAnd + ")"
)

const contractSQL = `SELECT c.what, CASE c.kind
 WHEN 'col_all' THEN coalesce((SELECT bool_and(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), false)
 WHEN 'col_none' THEN NOT coalesce((SELECT bool_or(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), true)
 WHEN 'table' THEN has_table_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, c.priv)
 WHEN 'policy' THEN EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND current_user::text = ANY (roles::text[]) AND cmd IN ('ALL', c.priv) AND permissive = 'PERMISSIVE')
 WHEN 'forced' THEN coalesce((SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = c.obj::regclass), false)
 WHEN 'policy_null' THEN NOT EXISTS (SELECT 1 FROM unnest(string_to_array(c.priv, ',')) k WHERE
   EXISTS (SELECT 1 FROM pg_policies p WHERE p.tablename = c.obj AND ` + appliesP + ` AND p.cmd IN (k, 'ALL') AND p.permissive = 'PERMISSIVE'
     AND (NOT ` + pinQ + ` AND p.qual !~ c.cols OR NOT ` + pinC + ` AND p.with_check !~ c.cols))
   AND NOT EXISTS (SELECT 1 FROM pg_policies r WHERE r.tablename = c.obj AND ` + appliesR + ` AND r.cmd IN (k, 'ALL') AND r.permissive = 'RESTRICTIVE'
     AND ` + pinRQ + ` AND ` + pinRC + ` AND (r.cmd = 'ALL' OR k = 'INSERT' AND r.with_check IS NOT NULL OR k <> 'INSERT' AND r.qual IS NOT NULL)))
 WHEN 'table_none' THEN NOT coalesce((SELECT bool_or(has_table_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x)) FROM unnest(string_to_array(c.priv, ',')) x), true)
 WHEN 'partitions_closed' THEN NOT EXISTS (SELECT 1 FROM pg_partition_tree(c.obj::regclass) t JOIN pg_class k ON k.oid = t.relid
   WHERE t.relid <> c.obj::regclass AND (NOT (k.relrowsecurity AND k.relforcerowsecurity) OR EXISTS (SELECT 1 FROM pg_policy q WHERE q.polrelid = t.relid)))
 WHEN 'any_none' THEN NOT has_any_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, c.priv)
 WHEN 'definer_pin' THEN coalesce((SELECT p.prosecdef AND p.proowner = 'draqen_definer'::regrole AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']
   AND md5(btrim(regexp_replace(p.prosrc, '\s+', ' ', 'g'))) = ANY (string_to_array(c.priv, ','))
   AND (SELECT array_agg(g ORDER BY g) FROM (SELECT DISTINCT a.grantee::regrole::text AS g FROM aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) a) x)
     = (SELECT array_agg(g ORDER BY g) FROM unnest(ARRAY['draqen_definer', coalesce(nullif(c.role, ''), current_user::text)]) g)
   FROM pg_proc p WHERE p.oid = to_regprocedure(c.obj)), false)
 WHEN 'restrictive_pin' THEN EXISTS (SELECT 1 FROM pg_policies r WHERE r.tablename = c.obj AND r.permissive = 'RESTRICTIVE' AND ` + appliesR + ` AND (r.cmd = c.priv OR r.cmd = 'ALL' AND c.cols = 'all')
   AND CASE WHEN c.priv IN ('SELECT', 'DELETE') THEN ` + pinQual + `
     WHEN c.priv = 'INSERT' THEN ` + pinIns + `
     ELSE ` + pinQual + ` AND ` + pinChk + ` END)
 WHEN 'no_restrictive_read' THEN NOT EXISTS (SELECT 1 FROM pg_policies r WHERE r.tablename = c.obj AND r.permissive = 'RESTRICTIVE' AND ` + appliesR + ` AND r.cmd <> 'INSERT')
 WHEN 'no_policy_for' THEN NOT EXISTS (SELECT 1 FROM pg_policies p WHERE p.tablename = c.obj AND c.priv = ANY (p.roles::text[]))
 WHEN 'public_ws_only' THEN NOT EXISTS (SELECT 1 FROM pg_policies p WHERE p.tablename = c.obj AND p.permissive = 'PERMISSIVE' AND 'public' = ANY (p.roles::text[])
   AND NOT (coalesce(p.qual, '') ~ c.cols AND coalesce(p.with_check, p.qual, '') ~ c.cols))
 WHEN 'policy_expr' THEN EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND policyname = c.priv AND qual ~ c.cols AND roles = '{draqen_definer}')
 WHEN 'not_member' THEN NOT pg_has_role(current_user, c.obj, 'MEMBER')
 WHEN 'no_bypass' THEN NOT coalesce((SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user), true)
 ELSE false END
 FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS c(what, kind, role, obj, priv, cols)`

// CheckRoleContract runs on a connection of the system role and reports every violation of RelayContract, or nil. It reads the catalogue
// only and never touches event data. A catalogue read failure, or a missing answer for a check, is a violation (fail closed).
func CheckRoleContract(ctx context.Context, q db.Querier) error {
	cols := make([][]string, 6)
	for _, c := range contractChecks {
		for i, v := range []string{c.what, c.kind, c.role, c.obj, c.priv, c.cols} {
			cols[i] = append(cols[i], v)
		}
	}
	var bad []string
	answered := 0
	err := sqlRows(ctx, q, contractSQL, []any{cols[0], cols[1], cols[2], cols[3], cols[4], cols[5]}, func(r pgx.Rows) error {
		var what string
		var ok bool
		if e := r.Scan(&what, &ok); e != nil {
			return e
		}
		answered++
		if !ok {
			bad = append(bad, what)
		}
		return nil
	})
	if err != nil || answered != len(contractChecks) {
		return fmt.Errorf("%w: catalogue read failed (%T)", ErrRoleContract, err)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%w: %s", ErrRoleContract, strings.Join(bad, "; "))
	}
	return nil
}
