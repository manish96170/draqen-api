-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44 follow-up, data-model 05 sla_pause_rules and issue_sla_pauses, base migrations note 5.3 option (b))
-- Foreign keys from sla_pause_rules.status_id and issue_sla_pauses.status_id to statuses (workflow module, F06-01: statuses(workspace_id, id) is UNIQUE). Composite tenant keys, each NOT VALID and then
-- VALIDATE in one transaction. ON DELETE: NO ACTION (the default). Statuses are never hard deleted (soft delete through deleted_at, no DELETE grant for the application); a status deletion first removes its
-- workspace pause rule (data-model 05 sla_pause_rules) and the pause history of issue_sla_pauses stays, so a physical delete of a referenced status must fail and not null or cascade the column.
-- The existing partial indexes on (workspace_id, status_id) support both keys. Grants: none (constraints only).
-- +goose Up
ALTER TABLE sla_pause_rules ADD CONSTRAINT fk_sla_pause_rules_status_id FOREIGN KEY (workspace_id, status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE sla_pause_rules VALIDATE CONSTRAINT fk_sla_pause_rules_status_id;
ALTER TABLE issue_sla_pauses ADD CONSTRAINT fk_issue_sla_pauses_status_id FOREIGN KEY (workspace_id, status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE issue_sla_pauses VALIDATE CONSTRAINT fk_issue_sla_pauses_status_id;
