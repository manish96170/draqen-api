-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 17). The policies of the tables whose RLS is keyed on membership and not on workspace_id alone (3.1, 3.2, 3.3, 3.11): they
-- read workspace_members, which did not exist when those tables were created. The tables were created with ENABLE and FORCE ROW LEVEL SECURITY and no policy, so they have
-- been closed (fail closed, nothing readable) until this file; every tenant table carries the canonical ws_isolation policy from its own file. The RLS suite of this unit
-- (tests/roles identity_base) proves enable, force, policy and tenant isolation of every table.
-- workspaces: SELECT own workspace or one where the user is an active or suspended member (workspace switcher; the second branch only sees the context workspace because
-- workspace_members itself is isolated, DEC-1), UPDATE only the context workspace; no INSERT or DELETE policy (workspaces are created and removed by definer functions).
-- users and auth_identities: readable for the user itself and for members of the context workspace; users may update their own row (profile columns by grant). All other
-- writes are the job of provisioning functions of F01. organizations: readable only when linked to the context workspace (3.11); writes by the instance admin path only.
-- Closed tables (no policy by design): local_credentials, auth_signing_keys, instance_admins, instance_auth_realms, instance_sessions, and the definer-only paths of F01 and F25
-- add their own policies TO their roles.
-- +goose Up
CREATE POLICY ws_read ON workspaces FOR SELECT USING (id = nullif(current_setting('app.workspace_id', true), '')::uuid
  OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id = workspaces.id AND wm.user_id = nullif(current_setting('app.user_id', true), '')::uuid AND wm.status IN ('active', 'suspended')));
CREATE POLICY ws_update ON workspaces FOR UPDATE USING (id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_read ON users FOR SELECT USING (id = nullif(current_setting('app.user_id', true), '')::uuid
  OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.user_id = users.id AND wm.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));
CREATE POLICY self_update ON users FOR UPDATE USING (id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (id = nullif(current_setting('app.user_id', true), '')::uuid);

CREATE POLICY member_read ON auth_identities FOR SELECT USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid
  OR EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.user_id = auth_identities.user_id AND wm.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));

CREATE POLICY linked_read ON organizations FOR SELECT USING (EXISTS (SELECT 1 FROM workspace_organizations wo
  WHERE wo.organization_id = organizations.id AND wo.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid));
