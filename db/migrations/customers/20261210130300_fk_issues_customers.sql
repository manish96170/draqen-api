-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 5; base migrations note 5.3, option (b))
-- The foreign keys FROM issues INTO customers and customer_contacts: issues.customer_id and issues.requester_contact_id, ON DELETE SET NULL of the column only (tickets are never deleted with the
-- customer, 3.2). The columns, their types and their FK-support indexes already exist in the issues module (F04-U50 created the customer columns of issues and issue_support), so the
-- ALTER TABLE issues ADD COLUMN file of step 5 is not needed and not written (hand-off to the issues module owner, see the PR). NOT VALID and then VALIDATE. Grants: none.
-- +goose Up
ALTER TABLE issues ADD CONSTRAINT fk_issues_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE SET NULL (customer_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_customer_id;
ALTER TABLE issues ADD CONSTRAINT fk_issues_requester_contact_id FOREIGN KEY (workspace_id, requester_contact_id) REFERENCES customer_contacts (workspace_id, id) ON DELETE SET NULL (requester_contact_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_requester_contact_id;
