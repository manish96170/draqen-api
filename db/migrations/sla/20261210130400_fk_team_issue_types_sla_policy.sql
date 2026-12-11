-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 2; base migrations note 5.3 and 5.5, option (b))
-- The foreign key FROM team_issue_types (config, F03-37) INTO sla_policies: the parent is the later module, so the child module could not create it. NOT VALID and then VALIDATE in one transaction;
-- ON DELETE SET NULL of the column only (a deleted policy leaves the team type without a pin). Tables are empty on a first install; on an upgrade the same statements are the expand step.
-- Grants: none (constraint only).
-- +goose Up
ALTER TABLE team_issue_types ADD CONSTRAINT fk_team_issue_types_sla_policy_id FOREIGN KEY (workspace_id, sla_policy_id) REFERENCES sla_policies (workspace_id, id) ON DELETE SET NULL (sla_policy_id) NOT VALID;
ALTER TABLE team_issue_types VALIDATE CONSTRAINT fk_team_issue_types_sla_policy_id;
