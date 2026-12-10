-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 13 and the SECURITY DEFINER function of step 14). Row level security of the 23 tenant tables of the module (every table with a
-- workspace_id column: ENABLE, FORCE and the canonical policy ws_isolation of DEC-1, the tenant RLS template of the step-1 file), the instance-row policies and the one definer
-- function. languages and blueprint_trusted_keys have no workspace_id and no RLS (instance level, SELECT only for draqen_app, 3.22 and 3.27).
-- Instance rows (workspace_id IS NULL: blueprints, blueprint_versions, the instance branding row): 3.0 gives tenants a SELECT policy over them, but migrationlint refuses any policy
-- for the app role other than the canonical one (rule tenant-policy-form), so tenants see only their own rows through the tables. The instance rows are readable for the
-- definer role (policy instance_rows_read TO draqen_definer, read-only column grants), the pattern of feature_flags: a definer function (the branding projection
-- config.branding_public of 3.24, blueprint listing) or a barrier view reads them for tenants. Instance writes belong to the instance-admin role draqen_instance, which is a cluster
-- object of lane A and does not exist yet: no runtime role writes an instance row (OPEN item of the PR; the same for ui_string_overrides writes).
-- NOT done here (OPEN item of the PR): the DELETE revoke on statuses (step 13). statuses is created by F06-01 in module workflow, which runs after config; the table has no DELETE grant
-- by omission and F06-01 must not grant it (its own grant block states the REVOKE).
-- config.resolve_custom_domain(hostname text) (3.25, step 14): SECURITY DEFINER, owner draqen_definer, search_path pinned, STABLE, EXECUTE for draqen_app only. The workspace and the
-- purpose of the ACTIVE custom domain of a host, or no row; nothing else about a domain (the definer role has SELECT on four columns and a policy limited to active rows) and no
-- other tenant data. It sits in this file and not in the late index file because that file is -- +notx and may hold only index statements. The privileges are set before the
-- ownership change (the 20260101000758 pattern); CREATE on schema config is lent to draqen_definer for it only.
-- +goose Up
ALTER TABLE workflow_transitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_transitions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workflow_transitions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workflow_transition_acl ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_transition_acl FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workflow_transition_acl USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workflow_gates ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_gates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workflow_gates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_issue_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_issue_types FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_issue_types USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE status_visibility ENABLE ROW LEVEL SECURITY;
ALTER TABLE status_visibility FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON status_visibility USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE status_deletion_plans ENABLE ROW LEVEL SECURITY;
ALTER TABLE status_deletion_plans FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON status_deletion_plans USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE custom_field_defs ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_field_defs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON custom_field_defs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE custom_field_options ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_field_options FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON custom_field_options USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE field_configs ENABLE ROW LEVEL SECURITY;
ALTER TABLE field_configs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON field_configs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE effective_field_configs ENABLE ROW LEVEL SECURITY;
ALTER TABLE effective_field_configs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON effective_field_configs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE field_change_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE field_change_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON field_change_jobs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE field_change_backups ENABLE ROW LEVEL SECURITY;
ALTER TABLE field_change_backups FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON field_change_backups USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE config_references ENABLE ROW LEVEL SECURITY;
ALTER TABLE config_references FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON config_references USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE terminology ENABLE ROW LEVEL SECURITY;
ALTER TABLE terminology FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON terminology USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_languages ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_languages FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_languages USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_regional ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_regional FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_regional USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE custom_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_domains FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON custom_domains USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE branding ENABLE ROW LEVEL SECURITY;
ALTER TABLE branding FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON branding USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE blueprints ENABLE ROW LEVEL SECURITY;
ALTER TABLE blueprints FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON blueprints USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE blueprint_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE blueprint_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON blueprint_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_blueprint_applications ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_blueprint_applications FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_blueprint_applications USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE user_prefs ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_prefs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON user_prefs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE ui_string_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE ui_string_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON ui_string_overrides USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY instance_rows_read ON blueprints FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE POLICY instance_rows_read ON blueprint_versions FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE POLICY instance_rows_read ON branding FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
GRANT SELECT ON blueprints, blueprint_versions, branding TO draqen_definer;

CREATE POLICY active_domain_resolve ON custom_domains FOR SELECT TO draqen_definer USING (status = 'active');
GRANT SELECT (workspace_id, hostname, purpose, status) ON custom_domains TO draqen_definer;

CREATE FUNCTION config.resolve_custom_domain(p_hostname text) RETURNS TABLE (workspace_id uuid, purpose text) LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
  SELECT d.workspace_id, d.purpose FROM public.custom_domains d WHERE d.hostname::text = lower(p_hostname) AND d.status = 'active'
$f$;
REVOKE ALL ON FUNCTION config.resolve_custom_domain(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION config.resolve_custom_domain(text) TO draqen_app;
GRANT CREATE ON SCHEMA config TO draqen_definer;
ALTER FUNCTION config.resolve_custom_domain(text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA config FROM draqen_definer;
