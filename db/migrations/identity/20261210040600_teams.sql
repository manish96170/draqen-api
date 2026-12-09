-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 8). teams (3.12), team_key_aliases (3.12.2), team_closure (3.13), team_members (3.14), and the foreign key from
-- invitation_teams to teams that the invitations file could not create (NOT VALID, then VALIDATE in the same file).
-- team_closure and team_members have natural keys and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- teams.default_workflow_id is created without its foreign key: workflows belong to module workflow, which adds the constraint NOT VALID, then VALIDATE (design note 5.3).
-- Triggers (3.12, 4.1): key vs alias in both directions, a private parent needs a private child, depth at most 5 and no cycle, an organisation child matches its parent,
-- the key is stored upper case, a key change keeps the old key as an alias (backstop of the service), only internal members join a team and not an archived team.
-- Grants: draqen_app reads, creates and edits teams and their closure and members; deletes closure and member rows and (the trigger re-taking an alias deletes it)
-- alias rows; teams are soft deleted (deleted_at) and purged by the retention job, which owns the DELETE.
-- +goose Up
CREATE TABLE teams (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  key citext NOT NULL,
  name text NOT NULL,
  description text,
  icon text,
  color text,
  sort_key text COLLATE "C" NOT NULL,
  is_private boolean NOT NULL DEFAULT false,
  parent_team_id uuid,
  organization_id uuid,
  default_workflow_id uuid,
  key_locked_at timestamptz,
  archived_at timestamptz,
  deleted_at timestamptz,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, parent_team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_teams_organization_id FOREIGN KEY (organization_id) REFERENCES organizations (id),
  CONSTRAINT fk_teams_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$' AND key::text = upper(key::text)),
  CHECK (parent_team_id IS DISTINCT FROM id),
  CHECK (version >= 1)
);
CREATE INDEX ix_teams_tree ON teams (workspace_id, parent_team_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_teams_visible ON teams (workspace_id, is_private) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX ix_teams_organization_id ON teams (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_teams_parent_team_id ON teams (workspace_id, parent_team_id) WHERE parent_team_id IS NOT NULL;
CREATE INDEX ix_teams_default_workflow_id ON teams (workspace_id, default_workflow_id) WHERE default_workflow_id IS NOT NULL;

CREATE TABLE team_key_aliases (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  reserved_only boolean NOT NULL DEFAULT false,
  purged_at timestamptz,
  key citext NOT NULL,
  retired_at timestamptz NOT NULL DEFAULT now(),
  retired_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE SET NULL (team_id),
  CONSTRAINT fk_team_key_aliases_retired_by_id FOREIGN KEY (retired_by_id) REFERENCES users (id),
  CHECK ((team_id IS NULL) = reserved_only),
  CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$' AND key::text = upper(key::text))
);
CREATE INDEX ix_team_key_aliases_team ON team_key_aliases (workspace_id, team_id);

CREATE TABLE team_closure (
  workspace_id uuid NOT NULL,
  ancestor_id uuid NOT NULL,
  descendant_id uuid NOT NULL,
  depth smallint NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (ancestor_id, descendant_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, ancestor_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, descendant_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  CHECK (depth BETWEEN 0 AND 5)
);
CREATE INDEX ix_team_closure_descendant ON team_closure (workspace_id, descendant_id);

CREATE TABLE team_members (
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  user_id uuid NOT NULL,
  team_role text NOT NULL DEFAULT 'member',
  added_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (team_id, user_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, team_id, user_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_team_members_added_by_id FOREIGN KEY (added_by_id) REFERENCES users (id),
  CHECK (team_role IN ('owner', 'member'))
);
CREATE INDEX ix_team_members_user ON team_members (workspace_id, user_id);
CREATE INDEX ix_team_members_owners ON team_members (workspace_id, team_id) WHERE team_role = 'owner';

ALTER TABLE invitation_teams ADD CONSTRAINT fk_invitation_teams_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE invitation_teams VALIDATE CONSTRAINT fk_invitation_teams_team_id;

ALTER TABLE teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_key_aliases ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_key_aliases FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_key_aliases USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_closure ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_closure FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_closure USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE team_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON teams FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON team_members FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_team_key_vs_alias() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.team_key_aliases a WHERE a.workspace_id = NEW.workspace_id AND a.key = NEW.key AND a.team_id IS DISTINCT FROM NEW.id) THEN
    RAISE EXCEPTION 'the team key % is an alias of another team', NEW.key USING ERRCODE = '23505';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_team_key_vs_alias BEFORE INSERT OR UPDATE OF key ON teams FOR EACH ROW EXECUTE FUNCTION identity.trg_team_key_vs_alias();

CREATE FUNCTION identity.trg_alias_key_vs_team() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.key = NEW.key AND t.id IS DISTINCT FROM NEW.team_id) THEN
    RAISE EXCEPTION 'the alias % is the key of another team', NEW.key USING ERRCODE = '23505';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_alias_key_vs_team BEFORE INSERT OR UPDATE OF key, team_id ON team_key_aliases FOR EACH ROW EXECUTE FUNCTION identity.trg_alias_key_vs_team();

CREATE FUNCTION identity.trg_team_key_retire() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  DELETE FROM public.team_key_aliases a WHERE a.workspace_id = NEW.workspace_id AND a.team_id = NEW.id AND a.key = NEW.key;
  INSERT INTO public.team_key_aliases (id, workspace_id, team_id, key) VALUES (gen_random_uuid(), OLD.workspace_id, OLD.id, OLD.key) ON CONFLICT (workspace_id, key) DO NOTHING;
  RETURN NULL;
END
$f$;
CREATE TRIGGER trg_team_key_retire AFTER UPDATE OF key ON teams FOR EACH ROW WHEN (OLD.key IS DISTINCT FROM NEW.key) EXECUTE FUNCTION identity.trg_team_key_retire();

CREATE FUNCTION identity.trg_team_purge_reserve() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  UPDATE public.team_key_aliases a SET team_id = NULL, reserved_only = true, purged_at = now() WHERE a.workspace_id = OLD.workspace_id AND a.team_id = OLD.id;
  RETURN OLD;
END
$f$;
CREATE TRIGGER trg_team_purge_reserve BEFORE DELETE ON teams FOR EACH ROW EXECUTE FUNCTION identity.trg_team_purge_reserve();

CREATE FUNCTION identity.trg_team_purge_key() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  INSERT INTO public.team_key_aliases (id, workspace_id, team_id, reserved_only, purged_at, key) SELECT gen_random_uuid(), OLD.workspace_id, NULL, true, now(), OLD.key
    WHERE EXISTS (SELECT 1 FROM public.workspaces w WHERE w.id = OLD.workspace_id) ON CONFLICT (workspace_id, key) DO NOTHING;
  RETURN NULL;
END
$f$;
CREATE TRIGGER trg_team_purge_key AFTER DELETE ON teams FOR EACH ROW EXECUTE FUNCTION identity.trg_team_purge_key();

CREATE FUNCTION identity.trg_team_tree() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_parent record;
  v_cur uuid := NEW.parent_team_id;
  v_depth int := 0;
BEGIN
  IF NEW.parent_team_id IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT p.is_private, p.organization_id INTO v_parent FROM public.teams p WHERE p.workspace_id = NEW.workspace_id AND p.id = NEW.parent_team_id;
  IF v_parent.is_private AND NOT NEW.is_private THEN
    RAISE EXCEPTION 'a child of a private team must be private' USING ERRCODE = '23514';
  END IF;
  IF NEW.organization_id IS NOT NULL AND NEW.organization_id IS DISTINCT FROM v_parent.organization_id THEN
    RAISE EXCEPTION 'a child team must belong to the organisation of its parent' USING ERRCODE = '23514';
  END IF;
  WHILE v_cur IS NOT NULL LOOP
    IF v_cur = NEW.id THEN
      RAISE EXCEPTION 'the team tree of % has a cycle', NEW.id USING ERRCODE = '23514';
    END IF;
    v_depth := v_depth + 1;
    IF v_depth > 5 THEN
      RAISE EXCEPTION 'a team can be at most 5 levels below a root' USING ERRCODE = '23514';
    END IF;
    SELECT p.parent_team_id INTO v_cur FROM public.teams p WHERE p.workspace_id = NEW.workspace_id AND p.id = v_cur;
  END LOOP;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_team_tree BEFORE INSERT OR UPDATE OF parent_team_id, is_private, organization_id ON teams FOR EACH ROW EXECUTE FUNCTION identity.trg_team_tree();
CREATE TRIGGER trg_team_org_cross_company BEFORE INSERT OR UPDATE OF organization_id ON teams FOR EACH ROW EXECUTE FUNCTION identity.trg_org_requires_cross_company('organization_id');

CREATE FUNCTION identity.trg_team_member_internal() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = NEW.user_id AND m.member_type = 'internal') THEN
    RAISE EXCEPTION 'only internal members can join a team' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'INSERT' AND EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.team_id AND t.archived_at IS NOT NULL) THEN
    RAISE EXCEPTION 'an archived team takes no new member' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_team_member_internal BEFORE INSERT OR UPDATE OF user_id ON team_members FOR EACH ROW EXECUTE FUNCTION identity.trg_team_member_internal();

REVOKE ALL ON teams, team_key_aliases, team_closure, team_members FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_team_key_vs_alias(), identity.trg_alias_key_vs_team(), identity.trg_team_key_retire(), identity.trg_team_purge_reserve(), identity.trg_team_purge_key(), identity.trg_team_tree(), identity.trg_team_member_internal() FROM PUBLIC;
GRANT SELECT ON teams TO draqen_app;
GRANT INSERT ON teams TO draqen_app;
GRANT UPDATE (key, name, description, icon, color, sort_key, is_private, parent_team_id, organization_id, default_workflow_id, key_locked_at, archived_at, deleted_at, version, updated_at) ON teams TO draqen_app;
GRANT SELECT ON team_key_aliases TO draqen_app;
GRANT INSERT ON team_key_aliases TO draqen_app;
GRANT UPDATE (team_id, reserved_only, purged_at) ON team_key_aliases TO draqen_app;
GRANT DELETE ON team_key_aliases TO draqen_app;
GRANT SELECT ON team_closure TO draqen_app;
GRANT INSERT ON team_closure TO draqen_app;
GRANT UPDATE (depth) ON team_closure TO draqen_app;
GRANT DELETE ON team_closure TO draqen_app;
GRANT SELECT ON team_members TO draqen_app;
GRANT INSERT ON team_members TO draqen_app;
GRANT UPDATE (team_role, added_by_id, updated_at) ON team_members TO draqen_app;
GRANT DELETE ON team_members TO draqen_app;
