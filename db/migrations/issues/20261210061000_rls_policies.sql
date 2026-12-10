-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 010). ENABLE and FORCE ROW LEVEL SECURITY and the DEC-1 policy ws_isolation on the 33 tables of the module, then the restrictive
-- guards of the data model (D-issues-3, 3.15, 3.19, 3.21, 3.24, 3.25, 3.22). A missing or empty app.workspace_id matches no row (fail closed), a missing or empty
-- app.member_type counts as customer. Restrictive policies only narrow the permissive tenant policy:
--  * comments: member type internal, or an external comment that is not soft-deleted (an internal comment never reaches a customer or guest connection, even with a query bug);
--  * attachments: internal, or visibility customer; worklogs: internal, or is_customer_visible; issue_events: internal, or visibility customer;
--  * issue_text_versions: internal only (customers have no access, 3.25);
--  * issue_drafts: the row of the context user only (drafts are private, 3.22).
-- The guards are scoped TO draqen_app, the only role of the module that acts for a user; the definer functions of the module (reassign_user) act for the workspace and are bound
-- by the permissive policy only.
-- The security_level_guard of issues is in the security predicate file (step 013). issue_events_default has ENABLE and FORCE from its own file and no policy of its own;
-- partitions made by the U67 creator copy the grants of the parent and are reached through the parent only.
-- Grants: none (policies only).
-- +goose Up
ALTER TABLE issue_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_types FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_types USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_type_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_type_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_type_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE resolutions ENABLE ROW LEVEL SECURITY;
ALTER TABLE resolutions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON resolutions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_counters FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_counters USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_issue_counts ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_issue_counts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_issue_counts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE labels ENABLE ROW LEVEL SECURITY;
ALTER TABLE labels FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON labels USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE components ENABLE ROW LEVEL SECURITY;
ALTER TABLE components FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON components USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE security_levels ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_levels FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON security_levels USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE security_level_owners ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_level_owners FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON security_level_owners USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE security_level_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_level_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON security_level_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE security_default_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_default_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON security_default_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issues ENABLE ROW LEVEL SECURITY;
ALTER TABLE issues FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issues USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_support ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_support FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_support USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_stats ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_stats FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_stats USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_assignees ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_assignees FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_assignees USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_labels ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_labels FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_labels USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_components ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_components FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_components USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_relations ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_relations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_relations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_subscribers ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_subscribers FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_subscribers USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE checklist_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE checklist_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON checklist_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE files ENABLE ROW LEVEL SECURITY;
ALTER TABLE files FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON files USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE comments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON comments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON attachments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE reactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE reactions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON reactions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE mentions ENABLE ROW LEVEL SECURITY;
ALTER TABLE mentions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON mentions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE worklogs ENABLE ROW LEVEL SECURITY;
ALTER TABLE worklogs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON worklogs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_events FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_events USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_text_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_text_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_text_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_undo_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_undo_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_undo_entries USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_drafts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_templates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_merges ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_merges FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_merges USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE external_refs ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_refs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON external_refs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON comments AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR (visibility = 'external' AND deleted_at IS NULL));
CREATE POLICY member_type_guard ON attachments AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR visibility = 'customer');
CREATE POLICY member_type_guard ON worklogs AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR is_customer_visible);
CREATE POLICY member_type_guard ON issue_events AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR visibility = 'customer');
CREATE POLICY member_type_guard ON issue_text_versions AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY private_drafts ON issue_drafts AS RESTRICTIVE TO draqen_app USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid);
