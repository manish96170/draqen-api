-- +module: platform
-- +phase: expand
-- Owner: F00 (U119, B52-6). The system role may read feature_flags_effective, so a worker or scheduler serves the no-actor, nil-workspace instance-default
-- case of the flags Engine (start-up and background loads) on its system pool instead of through a workspace actor. Read only: SELECT on the view and nothing
-- else; draqen_system keeps no privilege on feature_flags itself. A system transaction sets no app.workspace_id, so the view (owned by draqen_definer, whose
-- instance_defaults policy lets it read the workspace_id IS NULL rows, and whose ws_isolation policy matches no row without the GUC) shows the instance defaults only.
-- The view is owned by draqen_definer (20260101000500), so the migration role (a SET-only member) grants on it only as that role: the same SET LOCAL ROLE
-- window as U66 (20260101000610).
-- +goose Up
SET LOCAL ROLE draqen_definer;
GRANT SELECT ON feature_flags_effective TO draqen_system;
RESET ROLE;

SELECT ops.check_roles(true);
