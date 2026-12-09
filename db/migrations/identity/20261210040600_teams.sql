-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 8). teams, team_closure, team_members, team_key_aliases (data-model 01 sections 3.12 to 3.14) and invitation_teams (3.10), whose
-- foreign key to teams is added here, as step 8 of the plan says. teams.default_workflow_id and its foreign key are added by the 03 migration (R4) and are not
-- created here. Triggers: key against aliases and aliases against keys, private parent implies private child, same organisation as the parent, no cycle, at most 5
-- levels below a root (the plan caps are checked by the service), a team key change retires the old key into team_key_aliases (and a re-taken alias is removed),
-- team members are internal and not in an archived team, customers and guests get no invitation_teams rows, and a purged team leaves its keys reserved (D-08).
-- Surrogate ids: team_closure, team_members and invitation_teams have composite primary keys in the model; they get an id with a default for the migrationlint rule
-- UNIQUE (workspace_id, id) (open convention question, as in U81). Alias ids in the key-retire trigger come from gen_random_uuid(), not UUIDv7 (a backstop path).
-- +goose Up

CREATE TABLE teams (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  key text NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
  name text NOT NULL,
  description text,
  icon text,
  color text CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
  sort_key text COLLATE "C" NOT NULL,
  is_private boolean NOT NULL DEFAULT false,
  parent_team_id uuid,
  organization_id uuid REFERENCES organizations (id),
  key_locked_at timestamptz,
  archived_at timestamptz,
  deleted_at timestamptz,
  created_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id, parent_team_id) REFERENCES teams (workspace_id, id),
  CHECK (parent_team_id IS DISTINCT FROM id)
);
CREATE INDEX ix_teams_tree ON teams (workspace_id, parent_team_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_teams_private ON teams (workspace_id, is_private) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX ix_teams_organization_id ON teams (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_teams_parent_team_id ON teams (workspace_id, parent_team_id) WHERE parent_team_id IS NOT NULL;

CREATE TABLE team_closure (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  ancestor_id uuid NOT NULL,
  descendant_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  depth smallint NOT NULL CHECK (depth BETWEEN 0 AND 5),
  PRIMARY KEY (ancestor_id, descendant_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, ancestor_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, descendant_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_team_closure_descendant ON team_closure (workspace_id, descendant_id);

CREATE TABLE team_members (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  team_id uuid NOT NULL,
  user_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  team_role text NOT NULL DEFAULT 'member' CHECK (team_role IN ('owner', 'member')),
  added_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (team_id, user_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, team_id, user_id),
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE INDEX ix_team_members_user ON team_members (workspace_id, user_id);
CREATE INDEX ix_team_members_owner ON team_members (workspace_id, team_id) WHERE team_role = 'owner';

CREATE TABLE team_key_aliases (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  team_id uuid,
  reserved_only boolean NOT NULL DEFAULT false,
  purged_at timestamptz,
  key text NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
  retired_at timestamptz NOT NULL DEFAULT now(),
  retired_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE SET NULL (team_id),
  CHECK ((team_id IS NULL) = reserved_only)
);
CREATE INDEX ix_team_key_aliases_team ON team_key_aliases (workspace_id, team_id);

CREATE TABLE invitation_teams (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  invitation_id uuid NOT NULL,
  team_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  team_role text NOT NULL DEFAULT 'member' CHECK (team_role IN ('owner', 'member')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (invitation_id, team_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, invitation_id) REFERENCES invitations (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_invitation_teams_team ON invitation_teams (workspace_id, team_id);

CREATE FUNCTION identity.team_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  cur uuid := NEW.parent_team_id;
  n int := 0;
  p public.teams;
  sub int;
BEGIN
  IF TG_OP = 'INSERT' OR NEW.key IS DISTINCT FROM OLD.key THEN
    IF EXISTS (SELECT 1 FROM public.team_key_aliases a WHERE a.workspace_id = NEW.workspace_id AND a.key = NEW.key
        AND a.team_id IS DISTINCT FROM NEW.id) THEN
      RAISE EXCEPTION 'team key % is reserved by an alias of another team', NEW.key USING ERRCODE = '23505';
    END IF;
  END IF;
  IF NEW.parent_team_id IS NULL THEN
    RETURN NEW;
  END IF;
  WHILE cur IS NOT NULL LOOP
    n := n + 1;
    IF cur = NEW.id OR n > 5 THEN
      RAISE EXCEPTION 'the team tree has a cycle or is deeper than 5 levels' USING ERRCODE = '23514';
    END IF;
    SELECT * INTO p FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.id = cur;
    IF n = 1 THEN
      IF p.is_private AND NOT NEW.is_private THEN
        RAISE EXCEPTION 'a child of a private team must be private' USING ERRCODE = '23514';
      END IF;
      IF p.organization_id IS NOT NULL AND NEW.organization_id IS DISTINCT FROM p.organization_id THEN
        RAISE EXCEPTION 'a child team has the organization of its parent' USING ERRCODE = '23514';
      END IF;
    END IF;
    cur := p.parent_team_id;
  END LOOP;
  IF TG_OP = 'UPDATE' THEN
    WITH RECURSIVE s(id, d) AS (
      SELECT t.id, 0 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.id
      UNION ALL
      SELECT c.id, s.d + 1 FROM public.teams c JOIN s ON c.parent_team_id = s.id WHERE c.workspace_id = NEW.workspace_id AND s.d < 6)
    SELECT max(d) INTO sub FROM s;
    IF n + sub > 5 THEN
      RAISE EXCEPTION 'the team tree would be deeper than 5 levels' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.team_key_retire() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  DELETE FROM public.team_key_aliases a WHERE a.workspace_id = NEW.workspace_id AND a.team_id = NEW.id AND a.key = NEW.key;
  INSERT INTO public.team_key_aliases (id, workspace_id, team_id, key) VALUES (gen_random_uuid(), OLD.workspace_id, OLD.id, OLD.key)
    ON CONFLICT (workspace_id, key) DO NOTHING;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.team_purge_reserve() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  UPDATE public.team_key_aliases a SET team_id = NULL, reserved_only = true, purged_at = now() WHERE a.workspace_id = OLD.workspace_id AND a.team_id = OLD.id;
  INSERT INTO public.team_key_aliases (id, workspace_id, team_id, reserved_only, purged_at, key) VALUES (gen_random_uuid(), OLD.workspace_id, NULL, true, now(), OLD.key)
    ON CONFLICT (workspace_id, key) DO NOTHING;
  RETURN OLD;
END
$f$;

CREATE FUNCTION identity.alias_key_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT NEW.reserved_only AND EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.key = NEW.key AND t.id IS DISTINCT FROM NEW.team_id) THEN
    RAISE EXCEPTION 'alias key % equals the key of a live team', NEW.key USING ERRCODE = '23505';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.team_member_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = NEW.user_id AND m.member_type = 'internal') THEN
    RAISE EXCEPTION 'only internal members can join a team' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'INSERT' AND EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.team_id AND t.archived_at IS NOT NULL) THEN
    RAISE EXCEPTION 'an archived team takes no new members' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.invitation_team_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.invitations i WHERE i.workspace_id = NEW.workspace_id AND i.id = NEW.invitation_id AND i.member_type = 'internal') THEN
    RAISE EXCEPTION 'customers and guests are not invited to teams' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.team_check(), identity.team_key_retire(), identity.team_purge_reserve(), identity.alias_key_check(), identity.team_member_check(), identity.invitation_team_check() FROM PUBLIC;
CREATE TRIGGER trg_team_check BEFORE INSERT OR UPDATE OF key, parent_team_id, is_private, organization_id ON teams FOR EACH ROW EXECUTE FUNCTION identity.team_check();
CREATE TRIGGER trg_team_key_retire AFTER UPDATE OF key ON teams FOR EACH ROW WHEN (OLD.key IS DISTINCT FROM NEW.key) EXECUTE FUNCTION identity.team_key_retire();
CREATE TRIGGER trg_team_purge_reserve BEFORE DELETE ON teams FOR EACH ROW EXECUTE FUNCTION identity.team_purge_reserve();
CREATE TRIGGER trg_team_org_cross_company AFTER INSERT OR UPDATE OF organization_id ON teams FOR EACH ROW EXECUTE FUNCTION identity.org_requires_cross_company();
CREATE TRIGGER trg_alias_key_vs_team BEFORE INSERT OR UPDATE OF key, team_id ON team_key_aliases FOR EACH ROW EXECUTE FUNCTION identity.alias_key_check();
CREATE TRIGGER trg_team_member_internal AFTER INSERT OR UPDATE OF user_id, team_id ON team_members FOR EACH ROW EXECUTE FUNCTION identity.team_member_check();
CREATE TRIGGER trg_invitation_team_internal AFTER INSERT OR UPDATE OF invitation_id ON invitation_teams FOR EACH ROW EXECUTE FUNCTION identity.invitation_team_check();

REVOKE ALL ON teams, team_closure, team_members, team_key_aliases, invitation_teams FROM PUBLIC;
ALTER TABLE teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON teams FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE team_closure ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_closure FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_closure USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON team_members FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE team_key_aliases ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_key_aliases FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_key_aliases USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE invitation_teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitation_teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invitation_teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (id, workspace_id, key, name, description, icon, color, sort_key, is_private, parent_team_id, organization_id, key_locked_at, archived_at,
  deleted_at, created_by_id, created_at, updated_at, version) ON teams TO draqen_app;
GRANT INSERT (id, workspace_id, key, name, description, icon, color, sort_key, is_private, parent_team_id, organization_id, key_locked_at, archived_at,
  deleted_at, created_by_id, created_at, updated_at, version) ON teams TO draqen_app;
GRANT UPDATE (id, workspace_id, key, name, description, icon, color, sort_key, is_private, parent_team_id, organization_id, key_locked_at, archived_at,
  deleted_at, created_by_id, created_at, updated_at, version) ON teams TO draqen_app;
GRANT SELECT (workspace_id, ancestor_id, descendant_id, id, depth) ON team_closure TO draqen_app;
GRANT INSERT (workspace_id, ancestor_id, descendant_id, id, depth) ON team_closure TO draqen_app;
GRANT UPDATE (workspace_id, ancestor_id, descendant_id, id, depth) ON team_closure TO draqen_app;
GRANT DELETE ON team_closure TO draqen_app;
GRANT SELECT (workspace_id, team_id, user_id, id, team_role, added_by_id, created_at, updated_at) ON team_members TO draqen_app;
GRANT INSERT (workspace_id, team_id, user_id, id, team_role, added_by_id, created_at, updated_at) ON team_members TO draqen_app;
GRANT UPDATE (workspace_id, team_id, user_id, id, team_role, added_by_id, created_at, updated_at) ON team_members TO draqen_app;
GRANT DELETE ON team_members TO draqen_app;
GRANT SELECT (id, workspace_id, team_id, reserved_only, purged_at, key, retired_at, retired_by_id, created_at) ON team_key_aliases TO draqen_app;
GRANT INSERT (id, workspace_id, team_id, reserved_only, purged_at, key, retired_at, retired_by_id, created_at) ON team_key_aliases TO draqen_app;
GRANT UPDATE (id, workspace_id, team_id, reserved_only, purged_at, key, retired_at, retired_by_id, created_at) ON team_key_aliases TO draqen_app;
GRANT DELETE ON team_key_aliases TO draqen_app;
GRANT SELECT (workspace_id, invitation_id, team_id, id, team_role, created_at) ON invitation_teams TO draqen_app;
GRANT INSERT (workspace_id, invitation_id, team_id, id, team_role, created_at) ON invitation_teams TO draqen_app;
GRANT UPDATE (workspace_id, invitation_id, team_id, id, team_role, created_at) ON invitation_teams TO draqen_app;
GRANT DELETE ON invitation_teams TO draqen_app;
