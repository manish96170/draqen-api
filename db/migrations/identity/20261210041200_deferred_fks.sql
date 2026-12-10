-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 14, design note 5.3). The foreign keys the platform migrations left to the identity base unit because workspaces, users and
-- teams did not exist when they ran (rule of db/migrations-order.md: a foreign key whose target is created later is added by the later migration). Each is added NOT VALID,
-- then VALIDATED in the same file (the platform tables are empty on a fresh install; a database with rows is checked by VALIDATE). Promised in the platform headers:
-- config_epochs.workspace_id (20260101000710, ON DELETE CASCADE as promised there); workspace_id of the six tenant billing tables and vouchers.created_by_id,
-- voucher_redemptions.redeemed_by_id (20260101000730, no delete action: billing rows outlive a purge until it removes them); audit_verifications.requested_by_id
-- (20260101000750); retention_policies workspace_id, team_id and updated_by_id (20260101000759); glossaries.team_id (20260101000720, OPEN-FK-1).
-- Not added here (OPEN item of the PR): the workspace_id foreign key of the other platform tenant tables (config_drafts, config_versions, managed_secrets, audit_sinks, translation
-- tables, ...: not promised in their headers; OPEN-FK-4 names "the tenant tables" without a list), the FKs of settings, jobs, user_cursors and the other user-reference columns of
-- platform tables (not promised), and every foreign key into customers, workflows, issues and the other later modules (their units add them).
-- The step 14 targets of the identity tables themselves (workspace_members.customer_id and the like) are added by the module that creates the parent table.
-- +goose Up
ALTER TABLE config_epochs ADD CONSTRAINT fk_config_epochs_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE config_epochs VALIDATE CONSTRAINT fk_config_epochs_workspace_id;
ALTER TABLE voucher_redemptions ADD CONSTRAINT fk_voucher_redemptions_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE voucher_redemptions VALIDATE CONSTRAINT fk_voucher_redemptions_workspace_id;
ALTER TABLE workspace_discounts ADD CONSTRAINT fk_workspace_discounts_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE workspace_discounts VALIDATE CONSTRAINT fk_workspace_discounts_workspace_id;
ALTER TABLE seat_snapshots ADD CONSTRAINT fk_seat_snapshots_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE seat_snapshots VALIDATE CONSTRAINT fk_seat_snapshots_workspace_id;
ALTER TABLE billing_events ADD CONSTRAINT fk_billing_events_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE billing_events VALIDATE CONSTRAINT fk_billing_events_workspace_id;
ALTER TABLE subscriptions ADD CONSTRAINT fk_subscriptions_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE subscriptions VALIDATE CONSTRAINT fk_subscriptions_workspace_id;
ALTER TABLE invoices ADD CONSTRAINT fk_invoices_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE invoices VALIDATE CONSTRAINT fk_invoices_workspace_id;
ALTER TABLE vouchers ADD CONSTRAINT fk_vouchers_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE vouchers VALIDATE CONSTRAINT fk_vouchers_created_by_id;
ALTER TABLE voucher_redemptions ADD CONSTRAINT fk_voucher_redemptions_redeemed_by_id FOREIGN KEY (redeemed_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE voucher_redemptions VALIDATE CONSTRAINT fk_voucher_redemptions_redeemed_by_id;
ALTER TABLE audit_verifications ADD CONSTRAINT fk_audit_verifications_requested_by_id FOREIGN KEY (requested_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE audit_verifications VALIDATE CONSTRAINT fk_audit_verifications_requested_by_id;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_workspace_id;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) NOT VALID;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_team_id;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_updated_by_id FOREIGN KEY (updated_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_updated_by_id;
ALTER TABLE glossaries ADD CONSTRAINT fk_glossaries_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) NOT VALID;
ALTER TABLE glossaries VALIDATE CONSTRAINT fk_glossaries_team_id;
