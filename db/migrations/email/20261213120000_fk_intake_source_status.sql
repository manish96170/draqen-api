-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44 follow-up, data-model 05 intake_sources, base migrations note 5.3 option (b)). One constraint only.
-- intake_sources.initial_status_id -> statuses (workflow module, F06-01), composite tenant key, NOT VALID and then VALIDATE in one transaction. ON DELETE NO ACTION: statuses are soft deleted
-- and never physically removed, and a source must not silently lose its entry status. A null column is allowed (team default). Grants: none.
-- +goose Up
ALTER TABLE intake_sources ADD CONSTRAINT fk_intake_sources_initial_status_id FOREIGN KEY (workspace_id, initial_status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE intake_sources VALIDATE CONSTRAINT fk_intake_sources_initial_status_id;
