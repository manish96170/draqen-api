-- +module: workflow
-- +phase: expand
-- Owner: F06 (F06-01, base migrations design note 5.3, option (b)). The foreign keys INTO workflows and statuses from tables of earlier modules, each NOT VALID and then VALIDATE
-- in one transaction (the parent is the later module, so the child module could not create them):
--  * identity (F02-48): teams.default_workflow_id to workflows.
--  * config (F03-37): workflow_transitions (workflow, from and to status), workflow_gates (workflow), team_issue_types (workflow), status_visibility (status) and
--    status_deletion_plans (workflow, status).
--  * issues (F04-U50): issues.status_id to statuses (ON DELETE RESTRICT: statuses are never hard deleted).
-- NOT here: project_role_defaults.project_id to projects (module planning adds it) and cycle_completion_items.prev_status_id (module cycles, a later module, adds it).
-- The trigger check_transition_workflow of config (both statuses belong to the workflow) is active from this migration on: it did nothing while statuses did not exist.
-- Tables are empty on a first install, so VALIDATE scans nothing; on an upgrade the same statements are the expand step (NOT VALID takes no long lock).
-- Grants: none (constraints only).
-- +goose Up
ALTER TABLE teams ADD CONSTRAINT fk_teams_default_workflow_id FOREIGN KEY (workspace_id, default_workflow_id) REFERENCES workflows (workspace_id, id) NOT VALID;
ALTER TABLE teams VALIDATE CONSTRAINT fk_teams_default_workflow_id;
ALTER TABLE workflow_transitions ADD CONSTRAINT fk_workflow_transitions_workflow_id FOREIGN KEY (workspace_id, workflow_id) REFERENCES workflows (workspace_id, id) NOT VALID;
ALTER TABLE workflow_transitions VALIDATE CONSTRAINT fk_workflow_transitions_workflow_id;
ALTER TABLE workflow_transitions ADD CONSTRAINT fk_workflow_transitions_from_status_id FOREIGN KEY (workspace_id, from_status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE workflow_transitions VALIDATE CONSTRAINT fk_workflow_transitions_from_status_id;
ALTER TABLE workflow_transitions ADD CONSTRAINT fk_workflow_transitions_to_status_id FOREIGN KEY (workspace_id, to_status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE workflow_transitions VALIDATE CONSTRAINT fk_workflow_transitions_to_status_id;
ALTER TABLE workflow_gates ADD CONSTRAINT fk_workflow_gates_workflow_id FOREIGN KEY (workspace_id, workflow_id) REFERENCES workflows (workspace_id, id) NOT VALID;
ALTER TABLE workflow_gates VALIDATE CONSTRAINT fk_workflow_gates_workflow_id;
ALTER TABLE team_issue_types ADD CONSTRAINT fk_team_issue_types_workflow_id FOREIGN KEY (workspace_id, workflow_id) REFERENCES workflows (workspace_id, id) NOT VALID;
ALTER TABLE team_issue_types VALIDATE CONSTRAINT fk_team_issue_types_workflow_id;
ALTER TABLE status_visibility ADD CONSTRAINT fk_status_visibility_status_id FOREIGN KEY (workspace_id, status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE status_visibility VALIDATE CONSTRAINT fk_status_visibility_status_id;
ALTER TABLE status_deletion_plans ADD CONSTRAINT fk_status_deletion_plans_workflow_id FOREIGN KEY (workspace_id, workflow_id) REFERENCES workflows (workspace_id, id) NOT VALID;
ALTER TABLE status_deletion_plans VALIDATE CONSTRAINT fk_status_deletion_plans_workflow_id;
ALTER TABLE status_deletion_plans ADD CONSTRAINT fk_status_deletion_plans_status_id FOREIGN KEY (workspace_id, status_id) REFERENCES statuses (workspace_id, id) NOT VALID;
ALTER TABLE status_deletion_plans VALIDATE CONSTRAINT fk_status_deletion_plans_status_id;
ALTER TABLE issues ADD CONSTRAINT fk_issues_status_id FOREIGN KEY (workspace_id, status_id) REFERENCES statuses (workspace_id, id) ON DELETE RESTRICT NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_status_id;
