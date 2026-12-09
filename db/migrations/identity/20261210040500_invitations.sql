-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 7). invitations of data-model 01 section 3.10. invitation_teams is created with teams (20261210040600), because its
-- foreign key to teams needs the parent first. customer_id has no foreign key yet (customers is F14-44, option b). The token hash is never readable
-- by draqen_app (column list); acceptance is the definer function auth.redeem_invitation (F01, not part of this unit).
-- +goose Up

CREATE TABLE invitations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  email text NOT NULL CHECK (email = lower(email)),
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer', 'guest')),
  role_id uuid NOT NULL,
  customer_id uuid,
  organization_id uuid REFERENCES organizations (id),
  realm_id uuid,
  member_expires_at timestamptz,
  token_hash bytea NOT NULL,
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'revoked', 'expired')),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '14 days',
  invited_by_id uuid NOT NULL REFERENCES users (id),
  accepted_by_id uuid REFERENCES users (id),
  accepted_at timestamptz,
  revoked_at timestamptz,
  last_sent_at timestamptz,
  send_count smallint NOT NULL DEFAULT 1 CHECK (send_count BETWEEN 1 AND 5),
  batch_id uuid,
  message text CHECK (char_length(message) <= 1000),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id),
  CHECK ((member_type = 'customer') = (customer_id IS NOT NULL)),
  CHECK (member_type <> 'guest' OR member_expires_at IS NOT NULL)
);
CREATE UNIQUE INDEX ux_invitations_pending ON invitations (workspace_id, email) WHERE status = 'pending';
CREATE INDEX ix_invitations_list ON invitations (workspace_id, status, created_at DESC, id);
CREATE INDEX ix_invitations_email ON invitations (workspace_id, email);
CREATE INDEX ix_invitations_batch ON invitations (workspace_id, batch_id) WHERE batch_id IS NOT NULL;
CREATE INDEX ix_invitations_expiry ON invitations (expires_at) WHERE status = 'pending';
CREATE INDEX ix_invitations_role_id ON invitations (workspace_id, role_id);
CREATE INDEX ix_invitations_customer_id ON invitations (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_invitations_realm_id ON invitations (workspace_id, realm_id) WHERE realm_id IS NOT NULL;

REVOKE ALL ON invitations FROM PUBLIC;
ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invitations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON invitations FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (id, workspace_id, email, member_type, role_id, customer_id, organization_id, realm_id, member_expires_at, status, expires_at, invited_by_id,
  accepted_by_id, accepted_at, revoked_at, last_sent_at, send_count, batch_id, message, created_at, updated_at) ON invitations TO draqen_app;
GRANT INSERT (id, workspace_id, email, member_type, role_id, customer_id, organization_id, realm_id, member_expires_at, token_hash, status, expires_at,
  invited_by_id, accepted_by_id, accepted_at, revoked_at, last_sent_at, send_count, batch_id, message, created_at, updated_at) ON invitations TO draqen_app;
GRANT UPDATE (id, workspace_id, email, member_type, role_id, customer_id, organization_id, realm_id, member_expires_at, status, expires_at, invited_by_id,
  accepted_by_id, accepted_at, revoked_at, last_sent_at, send_count, batch_id, message, created_at, updated_at) ON invitations TO draqen_app;
GRANT DELETE ON invitations TO draqen_app;
