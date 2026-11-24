-- +module: platform
-- +phase: expand
-- Owner: F00 (U88). Grants of usage_events, ordered AFTER the roles migration of U58 (20260101000500): the table is created by
-- 20260101000320, before the roles exist, so it carries no privilege until this file runs. The flush transaction of the usage meter inserts
-- the crossing row and reads it for the conflict check as draqen_app (tenant context, RLS ws_isolation of 20260101000320 applies); nothing
-- else is needed: no UPDATE, no DELETE (retention is a system job, a separate grant with its own policy). licenses stays without any grant:
-- it is SYS-ONLY and its reader is a separate, reviewed definer path of the licensing owner (F25).
-- ORDERING: this file requires role draqen_app, created by U58 (#47, 20260101000500): merge #47 first. migrationlint refuses DO blocks, so
-- there is no guard; on a database without the role this statement fails loudly instead of leaving usage_events unusable.
-- +goose Up

GRANT SELECT, INSERT ON usage_events TO draqen_app;
