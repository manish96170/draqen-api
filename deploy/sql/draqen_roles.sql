-- Owner: F00-U58 (the SQL role script of F27-I02). Cluster-level DEC-1 roles of data-model/01 4.5.
-- Run by the privileged bootstrap role (CREATEROLE, for example the F27-I02 bootstrap action or a Neon project owner), NOT by the migration
-- role: roles are cluster objects and a managed Postgres may refuse CREATE ROLE to the role that runs migrations. The schema migration
-- 20260101000500_roles_and_grants.sql only needs these roles to exist and refuses to run (ops.check_roles) when one has the wrong shape.
-- Idempotent: a role that exists is never altered (an operator's credentials and settings survive) but it is VERIFIED: wrong attributes, a
-- membership outside the closed set below, wrong SET/INHERIT/ADMIN options, or membership of any role outside the draqen set (pg_* predefined
-- roles, a superuser, a provider admin role) make the script fail closed; nothing unsafe is silently kept and nothing is revoked on the operator's behalf.
-- Also grants draqen_definer (SET TRUE, INHERIT FALSE, ADMIN FALSE) to the migration role when a role named draqen_migrate or draqen_owner exists. A managed
-- owner with another name is declared once with ALTER DATABASE <db> SET draqen.migration_roles = '<owner>' and then runs that single GRANT itself. Every
-- other member of ANY draqen role, draqen_definer included, fails this script on every run (bootstrap is re-run on each deployment), and the same audit
-- (ops.role_report) runs at every process start, so a no-op migration run can never hide an outsider.
-- No passwords, no secrets: login roles are created without a password and the bootstrap action sets credentials afterwards.
-- No role gets SUPERUSER, BYPASSRLS, CREATEROLE, CREATEDB or REPLICATION. Memberships are the closed set of the DEC-1 matrix.
DO $roles$
DECLARE
  r record;
  v_bad text;
  v_mig text[];
  v_roles text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance', 'draqen_definer',
    'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access'];
BEGIN
  FOR r IN SELECT * FROM (VALUES
    ('draqen_app',               'LOGIN INHERIT'),
    ('draqen_worker',            'LOGIN NOINHERIT'),
    ('draqen_system',            'LOGIN NOINHERIT'),
    ('draqen_authn',             'LOGIN INHERIT'),
    ('draqen_public',            'LOGIN INHERIT'),
    ('draqen_reporting',         'LOGIN INHERIT'),
    ('draqen_rollup',            'LOGIN NOINHERIT'),
    ('draqen_instance',          'LOGIN NOINHERIT'),
    ('draqen_definer',           'NOLOGIN'),
    ('draqen_bulk_import',       'NOLOGIN'),
    ('draqen_security_assign',   'NOLOGIN'),
    ('draqen_security_override', 'NOLOGIN'),
    ('draqen_support_access',    'NOLOGIN')
  ) AS t (name, opts) LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r.name) THEN
      EXECUTE format('CREATE ROLE %I %s NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION', r.name, r.opts);
    END IF;
  END LOOP;

  SELECT string_agg(x.rolname, ', ') INTO v_bad FROM pg_roles x WHERE x.rolname = ANY (v_roles)
    AND (x.rolsuper OR x.rolbypassrls OR x.rolcreaterole OR x.rolcreatedb OR x.rolreplication
      OR (x.rolname IN ('draqen_definer', 'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access') AND x.rolcanlogin)
      OR (x.rolname IN ('draqen_worker', 'draqen_system', 'draqen_rollup', 'draqen_instance') AND x.rolinherit)
      OR (x.rolname IN ('draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance') AND NOT x.rolcanlogin));
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'draqen_roles: existing roles with the wrong attributes: %; fix or drop them deliberately, this script never alters a role', v_bad USING ERRCODE = '42501';
  END IF;

  -- approved migration principals: draqen_migrate, draqen_owner, the comma list of the database-level setting draqen.migration_roles (ALTER DATABASE
  -- ... SET, not overridable by a session) and the non-superuser CREATEROLE role that runs this script (PostgreSQL 16 gives the creator of a role an
  -- ADMIN-only membership edge that cannot be revoked by the creator). They are the only roles that may hold an edge on draqen_definer, and only SET-only.
  SELECT ARRAY['draqen_migrate', 'draqen_owner'] || coalesce((SELECT string_to_array(replace(string_agg(substr(c, 24), ','), ' ', ''), ',')
    FROM pg_db_role_setting s, unnest(s.setconfig) AS c WHERE s.setrole = 0 AND s.setdatabase = (SELECT oid FROM pg_database WHERE datname = current_database())
      AND c LIKE 'draqen.migration_roles=%'), '{}') INTO v_mig;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user AND rolcreaterole AND NOT rolsuper AND rolname <> ALL (v_roles)) THEN
    v_mig := v_mig || current_user::text;
  END IF;

  -- draqen_worker may SET ROLE into draqen_app and the privileged modes, never inherit them; draqen_security_assign is entered from draqen_app;
  -- draqen_migrate and draqen_owner (the two migration identities the runner accepts; each only when it exists) may SET ROLE draqen_definer to hand it the ownership of definer functions and views
  FOR r IN SELECT * FROM (VALUES
    ('draqen_app', 'draqen_worker'), ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'),
    ('draqen_support_access', 'draqen_worker'), ('draqen_security_assign', 'draqen_app'), ('draqen_definer', 'draqen_migrate'), ('draqen_definer', 'draqen_owner')
  ) AS t (g, m) LOOP
    CONTINUE WHEN NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r.m);
    IF NOT EXISTS (SELECT 1 FROM pg_auth_members x JOIN pg_roles a ON a.oid = x.roleid JOIN pg_roles b ON b.oid = x.member WHERE a.rolname = r.g AND b.rolname = r.m) THEN
      EXECUTE format('GRANT %I TO %I WITH SET TRUE, INHERIT FALSE, ADMIN FALSE', r.g, r.m);
    END IF;
  END LOOP;

  -- closed membership set: every edge touching a draqen role is one of the above with exactly SET TRUE, INHERIT FALSE, ADMIN FALSE, or (for an approved
  -- migration principal) the ADMIN-only creator edge. An unlisted member of ANY draqen role, draqen_definer included, fails the script on every run.
  SELECT string_agg(g.rolname || ' -> ' || u.rolname, ', ') INTO v_bad
    FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
    WHERE (g.rolname = ANY (v_roles) OR u.rolname = ANY (v_roles))
      AND NOT (
        ((m.set_option AND NOT m.inherit_option AND NOT m.admin_option) AND (
          (g.rolname, u.rolname) IN (('draqen_app', 'draqen_worker'), ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'),
            ('draqen_support_access', 'draqen_worker'), ('draqen_security_assign', 'draqen_app'))
          OR (g.rolname = 'draqen_definer' AND u.rolname = ANY (v_mig))))
        OR (m.admin_option AND NOT m.set_option AND NOT m.inherit_option AND g.rolname = ANY (v_roles) AND u.rolname = ANY (v_mig) AND NOT u.rolsuper));
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'draqen_roles: unexpected role memberships or membership options (granted role -> member; approved migration principals: %): %', array_to_string(v_mig, ', '), v_bad USING ERRCODE = '42501';
  END IF;
  SELECT string_agg(x || ' is a member of ' || o.rolname, ', ') INTO v_bad FROM unnest(v_roles) AS x, pg_roles o WHERE o.rolname <> ALL (v_roles) AND pg_has_role(x::name, o.oid, 'MEMBER');
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'draqen_roles: roles reach privileges outside the draqen set: %', v_bad USING ERRCODE = '42501';
  END IF;
  -- draqen_system is deliberately in no group: queue.CheckRoleContract refuses a system role that is a member of draqen_app, and tenant work
  -- of a claimed job runs on the draqen_app pool under the workspace context
END
$roles$;
