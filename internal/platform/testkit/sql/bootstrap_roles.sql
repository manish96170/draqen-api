-- TEST-ONLY bootstrap of a throwaway container. Runs once, as the superuser, never against another database. The DEC-1 roles come from the
-- real script deploy/sql/draqen_roles.sql; only draqen_migrate, the database and the throwaway passwords are test
-- fixtures (the script itself grants draqen_definer to draqen_migrate). Statements are separated by a line holding two semicolons.
CREATE ROLE draqen_migrate LOGIN PASSWORD '{{mig_pw}}' NOSUPERUSER NOBYPASSRLS CREATEDB NOCREATEROLE
;;
{{roles_sql}}
;;
ALTER ROLE draqen_app PASSWORD '{{app_pw}}'
;;
CREATE DATABASE draqen_tpl OWNER draqen_migrate
;;
REVOKE ALL ON DATABASE draqen_tpl FROM PUBLIC
;;
GRANT CONNECT ON DATABASE draqen_tpl TO draqen_app
