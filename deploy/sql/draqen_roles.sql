-- Owner: F00-U58 (the SQL role script of F27-I02). Cluster-level DEC-1 roles of data-model/01 4.5.
-- Run by the privileged bootstrap role (CREATEROLE, for example the F27-I02 bootstrap action or a Neon project owner), NOT by the migration
-- role: roles are cluster objects and a managed Postgres may refuse CREATE ROLE to the role that runs migrations. The schema migration
-- 20260101000500_roles_and_grants.sql only needs these roles to exist and refuses to run (ops.check_roles) when one has the wrong shape.
-- Idempotent: a role that exists is left alone (never altered, so an operator's credentials and settings survive); a second run changes nothing.
-- No passwords, no secrets: login roles are created without a password and the bootstrap action sets credentials afterwards.
-- No role gets SUPERUSER, BYPASSRLS, CREATEROLE, CREATEDB or REPLICATION. Memberships are the closed set of the DEC-1 matrix.
DO $roles$
DECLARE
  r record;
BEGIN
  FOR r IN SELECT * FROM (VALUES
    ('draqen_app',               'LOGIN INHERIT'),
    ('draqen_worker',            'LOGIN NOINHERIT'),
    ('draqen_system',            'LOGIN NOINHERIT'),
    ('draqen_authn',             'LOGIN INHERIT'),
    ('draqen_public',            'LOGIN INHERIT'),
    ('draqen_reporting',         'LOGIN INHERIT'),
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

  -- draqen_worker may SET ROLE into draqen_app and the privileged modes, never inherit them; draqen_security_assign is entered from draqen_app
  PERFORM 1 FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE g.rolname = 'draqen_app' AND u.rolname = 'draqen_worker';
  IF NOT FOUND THEN
    EXECUTE 'GRANT draqen_app TO draqen_worker WITH SET TRUE, INHERIT FALSE';
  END IF;
  FOR r IN SELECT * FROM (VALUES
    ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'),
    ('draqen_support_access', 'draqen_worker'), ('draqen_security_assign', 'draqen_app')
  ) AS t (g, m) LOOP
    PERFORM 1 FROM pg_auth_members x JOIN pg_roles a ON a.oid = x.roleid JOIN pg_roles b ON b.oid = x.member WHERE a.rolname = r.g AND b.rolname = r.m;
    IF NOT FOUND THEN
      EXECUTE format('GRANT %I TO %I WITH SET TRUE, INHERIT FALSE', r.g, r.m);
    END IF;
  END LOOP;
  -- draqen_system is deliberately in no group: queue.CheckRoleContract refuses a system role that is a member of draqen_app, and tenant work
  -- of a claimed job runs on the draqen_app pool under the workspace context
END
$roles$;
