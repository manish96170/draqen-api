-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 step 9 and 7.4)
-- ENABLE and FORCE ROW LEVEL SECURITY with the DEC-1 policy ws_isolation on the 8 tenant tables. A missing or empty app.workspace_id matches no row (fail closed). Email messages, addresses,
-- domains, sources, participants, suppressions and the loop state are never shown to a customer or guest (7.4: a customer sees the resulting external comment only): a RESTRICTIVE policy member_type_guard
-- TO draqen_app allows only app.member_type = 'internal' (a missing member type counts as customer). Grants: none (the grants are in the files that create the tables).
-- +goose Up
ALTER TABLE email_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_domains FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_domains USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE intake_sources ENABLE ROW LEVEL SECURITY;
ALTER TABLE intake_sources FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON intake_sources USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE email_addresses ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_addresses FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_addresses USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE email_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_messages FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_messages USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE email_message_attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_message_attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_message_attachments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE issue_email_participants ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_email_participants FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_email_participants USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE email_suppressions ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_suppressions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_suppressions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE email_loop_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_loop_state FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON email_loop_state USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON email_domains AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON intake_sources AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON email_addresses AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON email_messages AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON email_message_attachments AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON issue_email_participants AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON email_suppressions AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON email_loop_state AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
