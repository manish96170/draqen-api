-- +module: billing
-- +phase: expand
-- Owner: F25 (unit F25-instance-role, F25 doc section 3.1 item 1, 06 17.3). Grants the console role draqen_instance SELECT on instance_health_state, the item left open by 20261215020000.
-- The role is a cluster object created by deploy/sql/draqen_roles.sql (the draqen_rollup precedent), so this migration must not fail where the role is absent: the grant is skipped
-- then and ops.role_report reports the missing role. Re-running the grant is harmless.
-- +goose Up
DO $g$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'draqen_instance') THEN
    GRANT SELECT ON instance_health_state TO draqen_instance;
  END IF;
END
$g$;
