-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 7 and 7.4)
-- ENABLE and FORCE ROW LEVEL SECURITY with the DEC-1 policy ws_isolation on the 9 tenant tables. A missing or empty app.workspace_id matches no row (fail closed). Canned responses, macros, usage counters,
-- CSAT templates and presence are never shown to a customer or guest (7.4); a RESTRICTIVE policy member_type_guard TO draqen_app allows only app.member_type = 'internal' (a missing member type counts as
-- customer). csat_surveys and csat_responses keep the tenant policy only: a customer answers the survey of its own ticket in the ticket (the service checks the recipient). Grants: none.
-- +goose Up
ALTER TABLE canned_response_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE canned_response_categories FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON canned_response_categories USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE canned_responses ENABLE ROW LEVEL SECURITY;
ALTER TABLE canned_responses FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON canned_responses USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE canned_response_translations ENABLE ROW LEVEL SECURITY;
ALTER TABLE canned_response_translations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON canned_response_translations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE macros ENABLE ROW LEVEL SECURITY;
ALTER TABLE macros FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON macros USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE template_usage_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE template_usage_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON template_usage_daily USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE csat_survey_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE csat_survey_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON csat_survey_templates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE csat_surveys ENABLE ROW LEVEL SECURITY;
ALTER TABLE csat_surveys FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON csat_surveys USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE csat_responses ENABLE ROW LEVEL SECURITY;
ALTER TABLE csat_responses FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON csat_responses USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE presence ENABLE ROW LEVEL SECURITY;
ALTER TABLE presence FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON presence USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON canned_response_categories AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON canned_responses AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON canned_response_translations AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON macros AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON template_usage_daily AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON csat_survey_templates AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON presence AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
