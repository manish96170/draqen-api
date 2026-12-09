-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 14). The foreign keys the platform migrations promised to the identity base unit (design note section 5.3 row 18; batch 11 OPEN-FK-1, 3 and 4):
-- workspace_id -> workspaces on config_epochs (20260101000710), the billing tables (000730) and retention_policies (000759), team_id -> teams on glossaries (000720) and
-- retention_policies, and the user references of vouchers, voucher_redemptions, audit_verifications and retention_policies. Each is added NOT VALID and then validated, in
-- this one file (the tables are empty on a fresh install; platform runs first, so the parents exist). OPEN-FK-2 (glossaries.customer_id -> customers) is F14-44's.
-- NOT added, left to the owner (question in the PR): the other user references that data-model 06 lists but the platform files did not promise (settings.locked_by_id and
-- updated_by_id, config_drafts.created_by_id and updated_by_id, jobs.requested_by_id, user_cursors.user_id, workspace_plans.updated_by_id,
-- workspace_entitlement_overrides.created_by_id, licenses.installed_by_id, purge_runs.requested_by_id, feature_flags.updated_by_id, instance_config.updated_by_id):
-- those columns can hold system or non-user actors and existing platform suites write arbitrary ids there.
-- The design note sketched one fk_*_identity file per key from minute 17; one file keeps the rule 'one logical change each' and the same order guarantees.
-- +goose Up

ALTER TABLE config_epochs ADD CONSTRAINT fk_config_epochs_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE voucher_redemptions ADD CONSTRAINT fk_voucher_redemptions_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE workspace_discounts ADD CONSTRAINT fk_workspace_discounts_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE seat_snapshots ADD CONSTRAINT fk_seat_snapshots_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE billing_events ADD CONSTRAINT fk_billing_events_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE subscriptions ADD CONSTRAINT fk_subscriptions_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE invoices ADD CONSTRAINT fk_invoices_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_workspace_id FOREIGN KEY (workspace_id) REFERENCES workspaces (id) NOT VALID;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) NOT VALID;
ALTER TABLE retention_policies ADD CONSTRAINT fk_retention_policies_updated_by_id FOREIGN KEY (updated_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE glossaries ADD CONSTRAINT fk_glossaries_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) NOT VALID;
ALTER TABLE vouchers ADD CONSTRAINT fk_vouchers_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE voucher_redemptions ADD CONSTRAINT fk_voucher_redemptions_redeemed_by_id FOREIGN KEY (redeemed_by_id) REFERENCES users (id) NOT VALID;
ALTER TABLE audit_verifications ADD CONSTRAINT fk_audit_verifications_requested_by_id FOREIGN KEY (requested_by_id) REFERENCES users (id) NOT VALID;

ALTER TABLE config_epochs VALIDATE CONSTRAINT fk_config_epochs_workspace_id;
ALTER TABLE voucher_redemptions VALIDATE CONSTRAINT fk_voucher_redemptions_workspace_id;
ALTER TABLE workspace_discounts VALIDATE CONSTRAINT fk_workspace_discounts_workspace_id;
ALTER TABLE seat_snapshots VALIDATE CONSTRAINT fk_seat_snapshots_workspace_id;
ALTER TABLE billing_events VALIDATE CONSTRAINT fk_billing_events_workspace_id;
ALTER TABLE subscriptions VALIDATE CONSTRAINT fk_subscriptions_workspace_id;
ALTER TABLE invoices VALIDATE CONSTRAINT fk_invoices_workspace_id;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_workspace_id;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_team_id;
ALTER TABLE retention_policies VALIDATE CONSTRAINT fk_retention_policies_updated_by_id;
ALTER TABLE glossaries VALIDATE CONSTRAINT fk_glossaries_team_id;
ALTER TABLE vouchers VALIDATE CONSTRAINT fk_vouchers_created_by_id;
ALTER TABLE voucher_redemptions VALIDATE CONSTRAINT fk_voucher_redemptions_redeemed_by_id;
ALTER TABLE audit_verifications VALIDATE CONSTRAINT fk_audit_verifications_requested_by_id;
