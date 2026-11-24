package events

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const contractSQL = `SELECT c.what, CASE c.kind
 WHEN 'col_all' THEN coalesce((SELECT bool_and(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), false)
 WHEN 'col_none' THEN NOT coalesce((SELECT bool_or(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), true)
 WHEN 'table' THEN has_table_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, c.priv)
 WHEN 'policy' THEN EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND current_user::text = ANY (roles::text[]) AND cmd IN ('ALL', c.priv))
 WHEN 'forced' THEN coalesce((SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = c.obj::regclass), false)
 WHEN 'policy_null' THEN NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND (current_user::text = ANY (roles::text[]) OR 'public' = ANY (roles::text[]))
   AND cmd <> 'SELECT' AND (coalesce(qual, '(workspace_id IS NULL)') <> '(workspace_id IS NULL)' AND qual !~ c.cols OR coalesce(with_check, '(workspace_id IS NULL)') <> '(workspace_id IS NULL)' AND with_check !~ c.cols))
 WHEN 'policy_null_all' THEN NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND (current_user::text = ANY (roles::text[]) OR 'public' = ANY (roles::text[]))
   AND (coalesce(qual, '(workspace_id IS NULL)') <> '(workspace_id IS NULL)' AND qual !~ c.cols OR coalesce(with_check, '(workspace_id IS NULL)') <> '(workspace_id IS NULL)' AND with_check !~ c.cols))
 WHEN 'table_none' THEN NOT coalesce((SELECT bool_or(has_table_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x)) FROM unnest(string_to_array(c.priv, ',')) x), true)
 WHEN 'partitions' THEN NOT EXISTS (SELECT 1 FROM pg_partition_tree(c.obj::regclass) t, unnest(ARRAY[current_user::text, 'draqen_app']) r
   WHERE t.relid <> c.obj::regclass AND has_any_column_privilege(r, t.relid, 'SELECT,INSERT,UPDATE'))
 WHEN 'definer_exact' THEN coalesce((SELECT p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']
   AND btrim(regexp_replace(p.prosrc, '\s+', ' ', 'g')) = c.cols AND p.proowner::regrole::text NOT IN (current_user::text, 'draqen_app')
   AND NOT EXISTS (SELECT 1 FROM aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) a WHERE a.grantee = 0)
   AND NOT has_function_privilege('draqen_app', p.oid, 'EXECUTE') FROM pg_proc p WHERE p.oid = to_regprocedure(c.obj)), false)
 WHEN 'definer' THEN coalesce((SELECT has_function_privilege(current_user, p.oid, 'EXECUTE') AND p.prosecdef FROM pg_proc p WHERE p.oid = to_regprocedure(c.obj)), false)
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
