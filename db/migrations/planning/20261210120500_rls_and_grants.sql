-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 steps 2, 3 and 7). ENABLE and FORCE ROW LEVEL SECURITY with the DEC-1 policy ws_isolation on the tenant tables of the module, the restrictive guards,
-- and the grants. A missing or empty app.workspace_id matches no row (fail closed). Restrictive policies only narrow the permissive tenant policy:
--  * projects: a member of type internal, or a customer_visible project (a guest or customer connection never reads an internal project, even with a query bug);
--  * milestones: internal member, or a milestone of a customer_visible project; project_updates: internal member only;
--  * planning_events: internal member, or a row with visibility customer.
-- A missing app.member_type counts as customer. The guards are scoped TO draqen_app, the only role of the module that acts for a user.
-- Grants: none (policies only; the grants are in the files that create the tables).
-- +goose Up
ALTER TABLE projects ENABLE ROW LEVEL SECURITY;
ALTER TABLE projects FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON projects USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_labels ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_labels FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_labels USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_label_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_label_assignments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_label_assignments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_subscribers ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_subscribers FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_subscribers USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE milestones ENABLE ROW LEVEL SECURITY;
ALTER TABLE milestones FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON milestones USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_updates ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_updates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_updates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_dependencies ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_dependencies FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_dependencies USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_resources FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_resources USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_templates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE project_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_snapshots USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE initiatives ENABLE ROW LEVEL SECURITY;
ALTER TABLE initiatives FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON initiatives USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE initiative_updates ENABLE ROW LEVEL SECURITY;
ALTER TABLE initiative_updates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON initiative_updates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE planning_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE planning_events FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON planning_events USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON projects AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR visibility = 'customer_visible');
CREATE POLICY member_type_guard ON milestones AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR EXISTS (SELECT 1 FROM projects p WHERE p.workspace_id = milestones.workspace_id AND p.id = milestones.project_id AND p.visibility = 'customer_visible'));
CREATE POLICY member_type_guard ON project_updates AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');
CREATE POLICY member_type_guard ON planning_events AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR visibility = 'customer');
