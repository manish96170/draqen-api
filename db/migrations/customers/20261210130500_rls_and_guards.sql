-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 3 and 7.4)
-- ENABLE and FORCE ROW LEVEL SECURITY with the DEC-1 policy ws_isolation on the 10 tenant tables. A missing or empty app.workspace_id matches no row (fail closed). customer_notes, customer_requests,
-- customer_request_issues, customer_health_configs, customer_merges and customer_merge_items are never shown to a customer or guest (7.4: notes, requests, health, contract): a RESTRICTIVE policy
-- member_type_guard TO draqen_app allows only app.member_type = 'internal' (a missing member type counts as customer). customers, customer_tiers, customer_domains and customer_contacts keep the
-- tenant policy only: a customer member reads its own organisation through the API projection (customer.org.read, 3.2). Grants: none.
-- +goose Up
ALTER TABLE customer_tiers ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_tiers FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_tiers USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE customers FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customers USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_health_configs ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_health_configs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_health_configs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_domains FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_domains USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_contacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_contacts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_contacts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_notes FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_notes USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_request_issues ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_request_issues FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_request_issues USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_merges ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_merges FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_merges USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE customer_merge_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_merge_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_merge_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON customer_health_configs AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON customer_notes AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON customer_requests AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON customer_request_issues AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON customer_merges AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON customer_merge_items AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
