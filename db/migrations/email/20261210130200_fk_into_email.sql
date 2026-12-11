-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 steps 5 and 9; base migrations note 5.3, option (b))
-- The foreign keys INTO the email tables from tables of earlier modules: customer_requests.source_email_message_id (customers), comments.email_message_id and issues.intake_source_id (issues).
-- ON DELETE SET NULL of the column only. Each NOT VALID and then VALIDATE in one transaction. Grants: none.
-- +goose Up
ALTER TABLE customer_requests ADD CONSTRAINT fk_customer_requests_source_email_message_id FOREIGN KEY (workspace_id, source_email_message_id) REFERENCES email_messages (workspace_id, id) ON DELETE SET NULL (source_email_message_id) NOT VALID;
ALTER TABLE customer_requests VALIDATE CONSTRAINT fk_customer_requests_source_email_message_id;
ALTER TABLE comments ADD CONSTRAINT fk_comments_email_message_id FOREIGN KEY (workspace_id, email_message_id) REFERENCES email_messages (workspace_id, id) ON DELETE SET NULL (email_message_id) NOT VALID;
ALTER TABLE comments VALIDATE CONSTRAINT fk_comments_email_message_id;
ALTER TABLE issues ADD CONSTRAINT fk_issues_intake_source_id FOREIGN KEY (workspace_id, intake_source_id) REFERENCES intake_sources (workspace_id, id) ON DELETE SET NULL (intake_source_id) NOT VALID;
ALTER TABLE issues VALIDATE CONSTRAINT fk_issues_intake_source_id;
