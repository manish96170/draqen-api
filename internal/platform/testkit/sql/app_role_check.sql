WITH RECURSIVE reach(oid) AS (
  SELECT m.roleid FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.member WHERE r.rolname = current_user
  UNION
  SELECT m.roleid FROM pg_auth_members m JOIN reach ON m.member = reach.oid
), me AS (SELECT r.oid, r.rolsuper, r.rolbypassrls, r.rolcreaterole, r.rolcreatedb, r.rolreplication FROM pg_roles r WHERE r.rolname = current_user),
 own(oid) AS (SELECT oid FROM me UNION SELECT oid FROM reach)
SELECT current_user, session_user,
  (SELECT bool_or(rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication) FROM pg_roles WHERE oid IN (SELECT oid FROM own)),
  EXISTS (SELECT 1 FROM pg_class c WHERE c.relowner IN (SELECT oid FROM own) AND c.relnamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace))
    OR EXISTS (SELECT 1 FROM pg_namespace n WHERE n.nspowner IN (SELECT oid FROM own) AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast'))
    OR EXISTS (SELECT 1 FROM pg_proc p WHERE p.proowner IN (SELECT oid FROM own) AND p.pronamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace))
    OR EXISTS (SELECT 1 FROM pg_database d WHERE d.datdba IN (SELECT oid FROM own)),
  EXISTS (SELECT 1 FROM reach WHERE oid NOT IN (SELECT oid FROM pg_roles WHERE rolname = 'draqen_security_assign')) -- the one DEC-1 mode role granted to draqen_app (SET only, no INHERIT); its attributes are still checked above
