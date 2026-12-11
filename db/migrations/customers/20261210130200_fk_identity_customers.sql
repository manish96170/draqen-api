-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 3; base migrations note 5.3, option (b))
-- The foreign keys FROM tables of the identity module INTO customers (the parent is the later module): domain_join_rules.customer_id, workspace_members.customer_id, invitations.customer_id,
-- groups.customer_id, view_as_sessions.target_customer_id and issue_shares.customer_id. Each NOT VALID and then VALIDATE in one transaction (tables are empty on a first install; on an upgrade
-- the same statements are the expand step). No delete action: a customer with members, rules, invitations or shares is merged or archived, never hard-deleted by accident. Grants: none.
-- +goose Up
ALTER TABLE domain_join_rules ADD CONSTRAINT fk_domain_join_rules_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE domain_join_rules VALIDATE CONSTRAINT fk_domain_join_rules_customer_id;
ALTER TABLE workspace_members ADD CONSTRAINT fk_workspace_members_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE workspace_members VALIDATE CONSTRAINT fk_workspace_members_customer_id;
ALTER TABLE invitations ADD CONSTRAINT fk_invitations_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE invitations VALIDATE CONSTRAINT fk_invitations_customer_id;
ALTER TABLE groups ADD CONSTRAINT fk_groups_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE groups VALIDATE CONSTRAINT fk_groups_customer_id;
ALTER TABLE view_as_sessions ADD CONSTRAINT fk_view_as_sessions_target_customer_id FOREIGN KEY (workspace_id, target_customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE view_as_sessions VALIDATE CONSTRAINT fk_view_as_sessions_target_customer_id;
ALTER TABLE issue_shares ADD CONSTRAINT fk_issue_shares_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE issue_shares VALIDATE CONSTRAINT fk_issue_shares_customer_id;
