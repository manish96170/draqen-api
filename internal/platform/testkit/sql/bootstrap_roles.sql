-- TEST-ONLY and UNAPPROVED: no merged migration creates the DEC-1 roles yet (U58 and F27-I02 are gated). Runs once, as the superuser of
-- a throwaway container, never against another database. The placeholders are random per-cluster passwords. Statements are separated by a line holding two semicolons.
CREATE ROLE draqen_migrate LOGIN PASSWORD '{{mig_pw}}' NOSUPERUSER NOBYPASSRLS CREATEDB NOCREATEROLE
;;
CREATE ROLE draqen_app LOGIN PASSWORD '{{app_pw}}' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE
;;
CREATE DATABASE draqen_tpl OWNER draqen_migrate
;;
REVOKE ALL ON DATABASE draqen_tpl FROM PUBLIC
;;
GRANT CONNECT ON DATABASE draqen_tpl TO draqen_app
