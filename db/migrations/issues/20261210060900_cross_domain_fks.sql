-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 009; base migration design note 5.3, 5.5). The foreign keys INTO the tables of this module from tables of earlier
-- modules, each NOT VALID and then VALIDATE in one transaction (the parent is the later module, so the child module could not create them):
--  * config (F03-37): team_issue_types to issue_types and issue_templates; field_configs and effective_field_configs to issue_types; field_change_backups to issues;
--    branding logo_file_id, logo_dark_file_id and favicon_file_id to files.
--  * identity (F02-48, F02-02): issue_shares and invitation_shares to issues (ON DELETE CASCADE, 3.14: a purged issue takes its shares with it; the data model names no action for
--    invitation_shares, a pending share of a purged issue has nothing left to show).
-- The foreign keys FROM issues and its children to statuses, projects, milestones, cycles, customers, customer_contacts, intake_sources, email_messages, import jobs and sync
-- connectors are NOT here: those tables belong to modules that run after this one, and each of those modules adds its constraint NOT VALID, then VALIDATE (5.3). The same holds for
-- security_default_rules.project_id and team_role_defaults and project_role_defaults (workflow).
-- Tables are empty on a first install, so VALIDATE scans nothing; on an upgrade the same statements are the expand step (NOT VALID takes no long lock).
-- Grants: none (constraints only).
-- +goose Up
ALTER TABLE team_issue_types ADD CONSTRAINT fk_team_issue_types_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) NOT VALID;
ALTER TABLE team_issue_types VALIDATE CONSTRAINT fk_team_issue_types_issue_type_id;
ALTER TABLE team_issue_types ADD CONSTRAINT fk_team_issue_types_default_template_id FOREIGN KEY (workspace_id, default_template_id) REFERENCES issue_templates (workspace_id, id) NOT VALID;
ALTER TABLE team_issue_types VALIDATE CONSTRAINT fk_team_issue_types_default_template_id;
ALTER TABLE field_configs ADD CONSTRAINT fk_field_configs_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) NOT VALID;
ALTER TABLE field_configs VALIDATE CONSTRAINT fk_field_configs_issue_type_id;
ALTER TABLE effective_field_configs ADD CONSTRAINT fk_effective_field_configs_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) NOT VALID;
ALTER TABLE effective_field_configs VALIDATE CONSTRAINT fk_effective_field_configs_issue_type_id;
ALTER TABLE field_change_backups ADD CONSTRAINT fk_field_change_backups_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) NOT VALID;
ALTER TABLE field_change_backups VALIDATE CONSTRAINT fk_field_change_backups_issue_id;
ALTER TABLE branding ADD CONSTRAINT fk_branding_logo_file_id FOREIGN KEY (workspace_id, logo_file_id) REFERENCES files (workspace_id, id) NOT VALID;
ALTER TABLE branding VALIDATE CONSTRAINT fk_branding_logo_file_id;
ALTER TABLE branding ADD CONSTRAINT fk_branding_logo_dark_file_id FOREIGN KEY (workspace_id, logo_dark_file_id) REFERENCES files (workspace_id, id) NOT VALID;
ALTER TABLE branding VALIDATE CONSTRAINT fk_branding_logo_dark_file_id;
ALTER TABLE branding ADD CONSTRAINT fk_branding_favicon_file_id FOREIGN KEY (workspace_id, favicon_file_id) REFERENCES files (workspace_id, id) NOT VALID;
ALTER TABLE branding VALIDATE CONSTRAINT fk_branding_favicon_file_id;
ALTER TABLE issue_shares ADD CONSTRAINT fk_issue_shares_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE issue_shares VALIDATE CONSTRAINT fk_issue_shares_issue_id;
ALTER TABLE invitation_shares ADD CONSTRAINT fk_invitation_shares_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE invitation_shares VALIDATE CONSTRAINT fk_invitation_shares_issue_id;
