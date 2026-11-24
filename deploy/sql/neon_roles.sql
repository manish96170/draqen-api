-- Test fixture only (F00 U55): the role shape AssertRoles expects on a Neon project. F27-I71 owns the real script.
-- No passwords and no secrets: roles that log in get their credentials from the test harness.
CREATE ROLE neon_superuser NOLOGIN CREATEDB CREATEROLE;
CREATE ROLE draqen_owner NOLOGIN BYPASSRLS;
CREATE ROLE draqen_migrate NOLOGIN BYPASSRLS;
CREATE ROLE draqen_app LOGIN NOSUPERUSER NOBYPASSRLS NOINHERIT;
CREATE ROLE draqen_system LOGIN NOSUPERUSER NOBYPASSRLS NOINHERIT;
