-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 17). The membership based policies of the global tables (users, auth_identities, workspaces) and of organizations, and the RESTRICTIVE per-user
-- policy of user_sessions. ENABLE and FORCE RLS on the global tables was set with their creation, so they were closed until now; every tenant table got its ws_isolation
-- policy (DEC-1 form) in the file that created it, because a tenant table is never left without one. Policies (data-model 01 sections 3.1, 3.2, 3.3, 3.7, 3.11):
-- workspaces are read when they are the context workspace or the user is a member (writes only on the context workspace); users and auth_identities are read for the
-- acting user and for members of the context workspace, and only the acting user can update their profile row; organizations are read when linked to the context workspace;
-- user_sessions rows are visible to their user, or to everyone when app.is_admin is 1 (set by app.set_context only when the actor holds session.revoke.any).
-- Not covered by RLS by design: permission_atoms (no tenant data, SELECT only), oauth_instance_clients, auth_signing_keys, instance_auth_realms, instance_admins,
-- instance_sessions, local_credentials (no grant to any role: the auth and instance roles of data-model 01 4.5 are not in the DEC-1 matrix yet).
-- +goose Up

CREATE POLICY ws_select ON workspaces FOR SELECT USING (id = nullif(current_setting('app.workspace_id', true), '')::uuid OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id = workspaces.id AND wm.user_id = nullif(current_setting('app.user_id', true), '')::uuid AND wm.status IN ('active', 'suspended')));
CREATE POLICY ws_update ON workspaces FOR UPDATE USING (id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY users_select ON users FOR SELECT USING (id = nullif(current_setting('app.user_id', true), '')::uuid OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.user_id = users.id AND wm.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));
CREATE POLICY users_update_self ON users FOR UPDATE USING (id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (id = nullif(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY auth_identities_select ON auth_identities FOR SELECT USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.user_id = auth_identities.user_id AND wm.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));
CREATE POLICY organizations_select ON organizations FOR SELECT USING (EXISTS (SELECT 1 FROM workspace_organizations wo WHERE wo.organization_id = organizations.id AND wo.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));
CREATE POLICY own_or_admin ON user_sessions AS RESTRICTIVE FOR ALL USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid OR current_setting('app.is_admin', true) = '1');
