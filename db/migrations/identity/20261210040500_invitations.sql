-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 7). invitations and invitation_teams (3.10). invitation_shares is F02-02 and is not created here.
-- invitation_teams has the natural key (invitation_id, team_id) and no id column: it gets a surrogate id with a gen_random_uuid() default, never read, only for the
-- UNIQUE (workspace_id, id) that migrationlint requires. Its foreign key to teams is added by the teams file (teams do not exist yet), NOT VALID then VALIDATE.
-- Not created here: invitations.customer_id -> customers (module customers adds it NOT VALID, then VALIDATE).
-- Trigger: only invitations of internal members may carry teams (customers and guests must not have rows, 3.10).
-- Grants: draqen_app reads (never invitations.token_hash: column grant), creates, edits and deletes (the 180 day purge) under RLS. The acceptance path
-- auth.redeem_invitation(token_hash) is a pre-tenant definer function of F01 and is not created here (OPEN item of the PR).
-- +goose Up
CREATE TABLE invitations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  email citext NOT NULL,
  member_type text NOT NULL,
  role_id uuid NOT NULL,
  customer_id uuid,
  organization_id uuid,
  realm_id uuid,
  member_expires_at timestamptz,
  token_hash bytea NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  expires_at timestamptz NOT NULL DEFAULT now() + interval '14 days',
  invited_by_id uuid NOT NULL,
  accepted_by_id uuid,
  accepted_at timestamptz,
  revoked_at timestamptz,
  last_sent_at timestamptz,
  send_count smallint NOT NULL DEFAULT 1,
  batch_id uuid,
  message text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id),
  CONSTRAINT fk_invitations_organization_id FOREIGN KEY (organization_id) REFERENCES organizations (id),
  CONSTRAINT fk_invitations_invited_by_id FOREIGN KEY (invited_by_id) REFERENCES users (id),
  CONSTRAINT fk_invitations_accepted_by_id FOREIGN KEY (accepted_by_id) REFERENCES users (id),
  CHECK (member_type IN ('internal', 'customer', 'guest')),
  CHECK ((member_type = 'customer') = (customer_id IS NOT NULL)),
  CHECK (member_type <> 'guest' OR member_expires_at IS NOT NULL),
  CHECK (status IN ('pending', 'accepted', 'revoked', 'expired')),
  CHECK (send_count >= 1),
  CHECK (message IS NULL OR char_length(message) <= 1000)
);
CREATE UNIQUE INDEX ux_invitations_pending_email ON invitations (workspace_id, email) WHERE status = 'pending';
CREATE INDEX ix_invitations_list ON invitations (workspace_id, status, created_at DESC, id);
CREATE INDEX ix_invitations_email ON invitations (workspace_id, email);
CREATE INDEX ix_invitations_batch ON invitations (workspace_id, batch_id) WHERE batch_id IS NOT NULL;
CREATE INDEX ix_invitations_expiry ON invitations (expires_at) WHERE status = 'pending';
CREATE INDEX ix_invitations_role_id ON invitations (workspace_id, role_id);
CREATE INDEX ix_invitations_realm_id ON invitations (workspace_id, realm_id) WHERE realm_id IS NOT NULL;
CREATE INDEX ix_invitations_customer_id ON invitations (workspace_id, customer_id) WHERE customer_id IS NOT NULL;

CREATE TABLE invitation_teams (
  workspace_id uuid NOT NULL,
  invitation_id uuid NOT NULL,
  team_id uuid NOT NULL,
  team_role text NOT NULL DEFAULT 'member',
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (invitation_id, team_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, invitation_id) REFERENCES invitations (workspace_id, id) ON DELETE CASCADE,
  CHECK (team_role IN ('owner', 'member'))
);
CREATE INDEX ix_invitation_teams_team ON invitation_teams (workspace_id, team_id);

ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invitations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE invitation_teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitation_teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invitation_teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON invitations FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_invitation_team_internal() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.invitations i WHERE i.workspace_id = NEW.workspace_id AND i.id = NEW.invitation_id AND i.member_type = 'internal') THEN
    RAISE EXCEPTION 'only invitations of internal members carry teams' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_invitation_team_internal BEFORE INSERT OR UPDATE ON invitation_teams FOR EACH ROW EXECUTE FUNCTION identity.trg_invitation_team_internal();

REVOKE ALL ON invitations, invitation_teams FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_invitation_team_internal() FROM PUBLIC;
GRANT SELECT (id, workspace_id, email, member_type, role_id, customer_id, organization_id, realm_id, member_expires_at, status, expires_at, invited_by_id, accepted_by_id, accepted_at, revoked_at, last_sent_at, send_count, batch_id, message, created_at, updated_at) ON invitations TO draqen_app;
GRANT INSERT ON invitations TO draqen_app;
GRANT UPDATE (role_id, customer_id, organization_id, realm_id, member_expires_at, status, expires_at, accepted_by_id, accepted_at, revoked_at, last_sent_at, send_count, message, updated_at) ON invitations TO draqen_app;
GRANT DELETE ON invitations TO draqen_app;
GRANT SELECT ON invitation_teams TO draqen_app;
GRANT INSERT ON invitation_teams TO draqen_app;
GRANT UPDATE (team_role) ON invitation_teams TO draqen_app;
GRANT DELETE ON invitation_teams TO draqen_app;
