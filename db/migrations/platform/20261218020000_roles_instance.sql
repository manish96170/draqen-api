-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A), unit F25-instance-role (follow-up of F25-U01, F25 doc section 3.1). Adds the instance console login role draqen_instance to the closed role set of DEC-1
-- (data-model/01 4.5), the same way 20261210020000_roles_rollup.sql added draqen_rollup: LOGIN, NOINHERIT, no BYPASSRLS, no membership of any role and no member. The role
-- cannot read tenant tables (06 17.3); its only grant is SELECT on instance_health_state (billing migration of the same unit). Roles are cluster objects, so deploy/sql/draqen_roles.sql
-- creates and verifies it; this file only extends the catalogue audit ops.role_report (and so ops.check_roles and db.AssertRoleGraph at every process start) and fails with the
-- usual message when the role is missing. Passwords and the bootstrap order are owner items of F27-I02.
-- +goose Up
CREATE OR REPLACE FUNCTION ops.role_report(p_final boolean DEFAULT false) RETURNS text LANGUAGE plpgsql STABLE SET search_path = pg_catalog AS $f$
DECLARE
  v_all text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance', 'draqen_definer',
    'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access'];
  v_runtime text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance'];
  v_mig text[];
  v_msgs text[] := '{}';
  v_bad text;
BEGIN
  SELECT string_agg(n, ', ') INTO v_bad FROM unnest(v_all) AS n WHERE NOT EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname = n);
  IF v_bad IS NOT NULL THEN
    RETURN 'missing roles: ' || v_bad;
  END IF;
  SELECT ARRAY['draqen_migrate', 'draqen_owner'] || coalesce((SELECT string_to_array(replace(string_agg(substr(c, 24), ','), ' ', ''), ',')
    FROM pg_db_role_setting s, unnest(s.setconfig) AS c WHERE s.setrole = 0 AND s.setdatabase = (SELECT oid FROM pg_database WHERE datname = current_database())
      AND c LIKE 'draqen.migration_roles=%'), '{}') INTO v_mig;
  SELECT string_agg(r.rolname, ', ') INTO v_bad FROM pg_roles r WHERE r.rolname = ANY (v_all)
    AND (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication
      OR (r.rolname IN ('draqen_definer', 'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access') AND r.rolcanlogin)
      OR (r.rolname IN ('draqen_worker', 'draqen_system', 'draqen_rollup', 'draqen_instance') AND r.rolinherit)
      OR (r.rolname IN ('draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance') AND NOT r.rolcanlogin));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('roles with the wrong attributes: ' || v_bad);
  END IF;
  SELECT string_agg(g.rolname || ' -> ' || u.rolname, ', ') INTO v_bad
    FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
    WHERE (g.rolname = ANY (v_all) OR u.rolname = ANY (v_all))
      AND NOT (
        ((m.set_option AND NOT m.inherit_option AND NOT m.admin_option) AND (
          (g.rolname, u.rolname) IN (('draqen_app', 'draqen_worker'), ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'),
            ('draqen_support_access', 'draqen_worker'), ('draqen_security_assign', 'draqen_app'))
          OR (g.rolname = 'draqen_definer' AND u.rolname = ANY (v_mig))))
        OR (m.admin_option AND NOT m.set_option AND NOT m.inherit_option AND g.rolname = ANY (v_all) AND u.rolname = ANY (v_mig) AND NOT u.rolsuper));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('unexpected role memberships or membership options (granted role -> member; approved migration principals are draqen_migrate, draqen_owner and the database setting draqen.migration_roles): ' || v_bad);
  END IF;
  SELECT string_agg(r || ' is a member of ' || x.rolname, ', ') INTO v_bad FROM unnest(v_all) AS r, pg_roles x WHERE x.rolname <> ALL (v_all) AND pg_has_role(r::name, x.oid, 'MEMBER');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('roles reach privileges outside the draqen set: ' || v_bad);
  END IF;
  SELECT string_agg(r.rolname || ' ' || c, ', ') INTO v_bad FROM pg_db_role_setting s JOIN pg_roles r ON r.oid = s.setrole, unnest(s.setconfig) AS c
    WHERE r.rolname = ANY (v_all) AND split_part(c, '=', 1) IN ('role', 'session_authorization', 'row_security');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('role-level settings that switch role or row security: ' || v_bad);
  END IF;
  SELECT string_agg(n.nspname || ' (' || r || ')', ', ') INTO v_bad FROM pg_namespace n, unnest(v_runtime) AS r
    WHERE n.nspname IN ('public', 'platform', 'app', 'ops', 'audit') AND has_schema_privilege(r::name, n.oid, 'CREATE');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('CREATE on a schema for a runtime role or PUBLIC: ' || v_bad);
  END IF;
  SELECT string_agg(r, ', ') INTO v_bad FROM unnest(v_all) AS r WHERE has_database_privilege(r::name, current_database(), 'CREATE');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('CREATE on the database for: ' || v_bad);
  END IF;
  SELECT string_agg(d.defaclnamespace::regnamespace::text || ' ' || d.defaclobjtype::text, ', ') INTO v_bad
    FROM pg_default_acl d, aclexplode(d.defaclacl) AS a
    WHERE (a.grantee = 0 OR a.grantee IN (SELECT oid FROM pg_roles WHERE rolname = ANY (v_all))) AND d.defaclrole NOT IN (SELECT oid FROM pg_roles WHERE rolname = ANY (v_runtime));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('default privileges granting to PUBLIC or a draqen role: ' || v_bad);
  END IF;
  SELECT string_agg(o, ', ') INTO v_bad FROM (
    SELECT 'relation ' || c.oid::regclass::text AS o FROM pg_class c JOIN pg_roles r ON r.oid = c.relowner
      WHERE r.rolname = ANY (v_all) AND NOT (r.rolname = 'draqen_definer' AND c.relkind = 'v')
    UNION ALL SELECT 'function ' || p.oid::regprocedure::text FROM pg_proc p JOIN pg_roles r ON r.oid = p.proowner WHERE r.rolname = ANY (v_runtime)
    UNION ALL SELECT 'schema ' || n.nspname FROM pg_namespace n JOIN pg_roles r ON r.oid = n.nspowner WHERE r.rolname = ANY (v_all)
    UNION ALL SELECT 'database ' || d.datname FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE r.rolname = ANY (v_all)) AS x;
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('draqen roles own objects they must not own: ' || v_bad);
  END IF;
  IF p_final THEN
    SELECT string_agg(p.oid::regprocedure::text, ', ') INTO v_bad FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
      WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND (
        p.proowner <> 'draqen_definer'::regrole OR p.proacl IS NULL
        OR NOT EXISTS (SELECT 1 FROM unnest(coalesce(p.proconfig, '{}')) AS c WHERE c LIKE 'search_path=%')
        OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) AS x WHERE x.grantee = 0));
    IF v_bad IS NOT NULL THEN
      v_msgs := v_msgs || ('SECURITY DEFINER functions not owned by draqen_definer, without a pinned search_path or executable by PUBLIC: ' || v_bad);
    END IF;
    SELECT string_agg(c.relname, ', ') INTO v_bad FROM pg_class c WHERE c.relname IN ('feature_flags_effective', 'instance_config_public')
      AND c.relnamespace = 'public'::regnamespace AND c.relowner <> 'draqen_definer'::regrole;
    IF v_bad IS NOT NULL THEN
      v_msgs := v_msgs || ('views not owned by draqen_definer: ' || v_bad);
    END IF;
  END IF;
  RETURN array_to_string(v_msgs, '; ');
END
$f$;
REVOKE ALL ON FUNCTION ops.role_report(boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.role_report(boolean) TO draqen_app, draqen_worker, draqen_system;

SELECT ops.check_roles();
