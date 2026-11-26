-- +module: platform
-- +phase: expand
-- Owner: F00 scheduler role-contract follow-up. The scheduler needs only due-time metadata and the dispatch marker while running as
-- draqen_system. It does not receive payload, result, workspace_id, or any additional write privilege.
-- +goose Up

GRANT SELECT (created_at, dispatched_at), UPDATE (dispatched_at) ON jobs TO draqen_system;
