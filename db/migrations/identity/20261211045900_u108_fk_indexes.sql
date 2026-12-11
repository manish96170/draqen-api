-- +module: identity
-- +phase: expand
-- +notx
-- Owner: F00 (U108 follow-up, uncounted; claim F00-U108-fks). Child-side indexes for the two plain user foreign keys added by 20261211050000_u108_deferred_fks: a delete or key
-- change on users must find the referencing rows without a sequential scan, so user_id and owner_id lead the key (the existing ix_user_integration_accounts_user and ix_rules_owner
-- lead with workspace_id and the latter is partial). The composite foreign keys (workspace_id, team_id) and (workspace_id, run_as_role_id) are already led by
-- ix_integrations_team_id and ix_rules_run_as_role_id. Built CONCURRENTLY outside a transaction (expand-plain-index) and sorted before the foreign key file.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_user_integration_accounts_user_id ON user_integration_accounts (user_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_rules_owner_id ON rules (owner_id);
