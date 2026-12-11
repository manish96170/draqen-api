-- +module: identity
-- +phase: expand
-- Owner: F00 (U108 follow-up, uncounted; claim F00-U108-fks). The four foreign keys the U108 platform files left to the identity base because teams, users and roles did not exist
-- when they ran (20261210020100 integrations_core and 20261210020200 rules_core headers; rule of db/migrations-order.md). Same mechanism as 20261210041200_deferred_fks: an identity
-- file adds a foreign key onto a platform table, each NOT VALID and then VALIDATED in this file (a database with rows is checked by VALIDATE; the U108 tables are empty on a fresh
-- install). Shapes follow docs data-model 06: tenant references are composite with workspace_id (teams, roles), user references are plain (users is a global table).
-- NO ACTION on delete (the model names none): integrations and rules are soft-deleted and users are never hard-deleted while referenced. A NULL team_id or run_as_role_id passes (MATCH SIMPLE).
-- +goose Up
ALTER TABLE integrations ADD CONSTRAINT fk_integrations_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) NOT VALID;
ALTER TABLE integrations VALIDATE CONSTRAINT fk_integrations_team_id;
ALTER TABLE user_integration_accounts ADD CONSTRAINT fk_user_integration_accounts_user_id FOREIGN KEY (user_id) REFERENCES users (id) NOT VALID;
ALTER TABLE user_integration_accounts VALIDATE CONSTRAINT fk_user_integration_accounts_user_id;
ALTER TABLE rules ADD CONSTRAINT fk_rules_owner_id FOREIGN KEY (owner_id) REFERENCES users (id) NOT VALID;
ALTER TABLE rules VALIDATE CONSTRAINT fk_rules_owner_id;
ALTER TABLE rules ADD CONSTRAINT fk_rules_run_as_role_id FOREIGN KEY (workspace_id, run_as_role_id) REFERENCES roles (workspace_id, id) NOT VALID;
ALTER TABLE rules VALIDATE CONSTRAINT fk_rules_run_as_role_id;
