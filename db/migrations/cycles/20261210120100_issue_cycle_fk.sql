-- +module: cycles
-- +phase: expand
-- Owner: F11 module, written by F10 (F10-92, data-model 04 section 19 step 5; base migrations note 5.3, option (b)). issues.cycle_id -> cycles, NOT VALID then VALIDATE in one
-- transaction (issues is an earlier module than cycles; the parent is the later module). ON DELETE SET NULL of the column only (the cycle row is soft-deleted in practice).
-- Same-team check (cycle.team_id = issue.team_id) is a trigger of module issues (02) and is not repeated here. Grants: none (constraints only).
-- +goose Up
ALTER TABLE issues ADD CONSTRAINT fk_issues_cycle_id FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id) ON DELETE SET NULL (cycle_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_cycle_id;
