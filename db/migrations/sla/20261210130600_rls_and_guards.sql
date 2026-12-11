-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 2 and 7.4)
-- ENABLE and FORCE ROW LEVEL SECURITY with the DEC-1 policy ws_isolation on the 13 tenant tables of the module. A missing or empty app.workspace_id matches no row (fail closed). Every table of the module
-- is internal data (7.4: calendars, policies, timers and pause reasons are never shown to a customer or guest): a RESTRICTIVE policy member_type_guard TO draqen_app allows only
-- app.member_type = 'internal'; a missing member type counts as customer. Grants: none (the grants are in the files that create the tables).
-- +goose Up
ALTER TABLE calendars ENABLE ROW LEVEL SECURITY;
ALTER TABLE calendars FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON calendars USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE calendar_hours ENABLE ROW LEVEL SECURITY;
ALTER TABLE calendar_hours FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON calendar_hours USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE holidays ENABLE ROW LEVEL SECURITY;
ALTER TABLE holidays FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON holidays USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_calendar_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_calendar_assignments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_calendar_assignments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_policies FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_policies USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_policy_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_policy_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_policy_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_targets ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_targets FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_targets USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_applicability_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_applicability_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_applicability_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_pause_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_pause_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_pause_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_escalation_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_escalation_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_escalation_steps USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE issue_sla ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_sla FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_sla USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE issue_sla_pauses ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_sla_pauses FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_sla_pauses USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_overrides USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON calendars AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON calendar_hours AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON holidays AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_calendar_assignments AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_policies AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_policy_versions AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_targets AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_applicability_rules AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_pause_rules AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_escalation_steps AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON issue_sla AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON issue_sla_pauses AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON sla_overrides AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
