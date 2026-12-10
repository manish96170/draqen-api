-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 step 5; base migrations note 5.3 and 5.5, option (b) under R0 and R1'). The foreign keys FROM tables of earlier modules INTO the planning tables,
-- each NOT VALID and then VALIDATE in one transaction (the parent is the later module, so the child module could not create them): issues.project_id and issues.milestone_id (ON DELETE SET NULL
-- of the column only) and security_default_rules.project_id (ON DELETE CASCADE). issues.cycle_id is in the cycles module.
-- NOT done here (OPEN item of the PR): project_role_defaults.project_id -> projects (the table belongs to the workflow module, F06-01, which is not merged).
-- Tables are empty on a first install, so VALIDATE scans nothing; on an upgrade the same statements are the expand step. Grants: none (constraints only).
-- +goose Up
ALTER TABLE issues ADD CONSTRAINT fk_issues_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE SET NULL (project_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_project_id;
ALTER TABLE issues ADD CONSTRAINT fk_issues_milestone_id FOREIGN KEY (workspace_id, milestone_id) REFERENCES milestones (workspace_id, id) ON DELETE SET NULL (milestone_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_milestone_id;
ALTER TABLE security_default_rules ADD CONSTRAINT fk_security_default_rules_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE security_default_rules VALIDATE CONSTRAINT fk_security_default_rules_project_id;
