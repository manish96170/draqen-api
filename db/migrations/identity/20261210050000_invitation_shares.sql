-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-02, data-model 01 section 3.10.1). invitation_shares: the issues a guest or customer is invited to see; accepting the invitation turns each row into an issue_shares row
-- in the same transaction (service rule, F02-12). Cascades with the invitation (retention: the invitation purge, 180 days after it is no longer pending).
-- Not created here (module issues adds it NOT VALID, then VALIDATE, in the deferred-FK step of F04-U50): the foreign key (workspace_id, issue_id) -> issues (workspace_id, id).
-- Trigger: the invitation must be of member_type guest or customer (3.10.1). The member_type of an invitation is not edited after creation, so no trigger on invitations.
-- Grants: draqen_app reads, creates, edits (level, note) and deletes under RLS; the epoch trigger list of 3.2 does not include this table (the share exists from accept time).
-- +goose Up
CREATE TABLE invitation_shares (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  invitation_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  level text NOT NULL DEFAULT 'view',
  note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (invitation_id, issue_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, invitation_id) REFERENCES invitations (workspace_id, id) ON DELETE CASCADE,
  CHECK (level IN ('view', 'comment', 'edit')),
  CHECK (note IS NULL OR char_length(note) <= 500)
);
CREATE INDEX ix_invitation_shares_issue ON invitation_shares (workspace_id, issue_id);
CREATE INDEX ix_invitation_shares_invitation ON invitation_shares (workspace_id, invitation_id);

ALTER TABLE invitation_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitation_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invitation_shares USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON invitation_shares FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_invitation_share_external() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.invitations i WHERE i.workspace_id = NEW.workspace_id AND i.id = NEW.invitation_id AND i.member_type IN ('guest', 'customer')) THEN
    RAISE EXCEPTION 'an invitation share belongs to a guest or customer invitation' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_invitation_share_external BEFORE INSERT OR UPDATE OF invitation_id ON invitation_shares FOR EACH ROW EXECUTE FUNCTION identity.trg_invitation_share_external();

REVOKE ALL ON invitation_shares FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_invitation_share_external() FROM PUBLIC;
GRANT SELECT ON invitation_shares TO draqen_app;
GRANT INSERT ON invitation_shares TO draqen_app;
GRANT UPDATE (level, note, updated_at) ON invitation_shares TO draqen_app;
GRANT DELETE ON invitation_shares TO draqen_app;
