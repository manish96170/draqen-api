-- +module: workflow
-- +phase: expand
-- Owner: F06 (F06-01, data-model 03 section 12 step 7). team_role_defaults (3.17) and project_role_defaults (3.18): default people of a role field per team (and optionally issue type)
-- or per project. A NULL user_id is the explicit "no default" row and blocks inheritance. Rows are removed by 01's offboarding hook and by the parent purge, so they are deleted
-- by draqen_app and carry no updated_at (the data model lists created_at only).
-- Foreign keys created here: workspace, teams, issue_types, custom_field_defs and workspace_members. NOT created here: project_role_defaults.project_id to projects. The projects
-- table belongs to module planning, which runs after workflow, so the later module adds the constraint NOT VALID, then VALIDATE (design note 5.3); the column and its index exist.
-- Triggers (invoker): the field must be a role field; a field of type user holds at most one non-null user per scope (team, field, type; project, field). Writers of one scope are
-- serialised with a transaction advisory lock (a row without a workspace is left to NOT NULL and row level security), so two concurrent inserts cannot both pass the count.
-- RLS (ENABLE, FORCE, canonical ws_isolation) and grants (draqen_app only) are at the end of this file.
-- +goose Up
CREATE TABLE team_role_defaults (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  field_id uuid NOT NULL,
  issue_type_id uuid,
  user_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_team_role_defaults_scope UNIQUE NULLS NOT DISTINCT (team_id, field_id, issue_type_id, user_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_team_role_defaults_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_team_role_defaults_field_id FOREIGN KEY (workspace_id, field_id) REFERENCES custom_field_defs (workspace_id, id),
  CONSTRAINT fk_team_role_defaults_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id),
  CONSTRAINT fk_team_role_defaults_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE INDEX ix_team_role_defaults_lookup ON team_role_defaults (team_id, field_id);
CREATE INDEX ix_team_role_defaults_user_id ON team_role_defaults (workspace_id, user_id);
CREATE INDEX ix_team_role_defaults_field_id ON team_role_defaults (workspace_id, field_id);
CREATE INDEX ix_team_role_defaults_issue_type_id ON team_role_defaults (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;

CREATE TABLE project_role_defaults (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  field_id uuid NOT NULL,
  user_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_project_role_defaults_scope UNIQUE NULLS NOT DISTINCT (project_id, field_id, user_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_project_role_defaults_field_id FOREIGN KEY (workspace_id, field_id) REFERENCES custom_field_defs (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_project_role_defaults_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE INDEX ix_project_role_defaults_lookup ON project_role_defaults (project_id, field_id);
CREATE INDEX ix_project_role_defaults_user_id ON project_role_defaults (workspace_id, user_id);
CREATE INDEX ix_project_role_defaults_field_id ON project_role_defaults (workspace_id, field_id);

CREATE FUNCTION workflow.trg_team_role_default() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_role boolean;
  v_type text;
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT d.is_role_field, d.type INTO v_role, v_type FROM public.custom_field_defs d WHERE d.workspace_id = NEW.workspace_id AND d.id = NEW.field_id;
  IF v_role IS NOT TRUE THEN
    RAISE EXCEPTION 'the field of a role default must be a role field' USING ERRCODE = '23514';
  END IF;
  IF v_type = 'user' AND NEW.user_id IS NOT NULL THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('team_role_defaults:' || NEW.team_id || ':' || NEW.field_id || ':' || coalesce(NEW.issue_type_id::text, ''), 0));
    IF EXISTS (SELECT 1 FROM public.team_role_defaults r WHERE r.team_id = NEW.team_id AND r.field_id = NEW.field_id AND r.issue_type_id IS NOT DISTINCT FROM NEW.issue_type_id
        AND r.user_id IS NOT NULL AND r.id <> NEW.id) THEN
      RAISE EXCEPTION 'a user field takes at most one default user per team and type' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER team_role_defaults_check BEFORE INSERT OR UPDATE OF field_id, issue_type_id, user_id ON team_role_defaults FOR EACH ROW EXECUTE FUNCTION workflow.trg_team_role_default();

CREATE FUNCTION workflow.trg_project_role_default() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_role boolean;
  v_type text;
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT d.is_role_field, d.type INTO v_role, v_type FROM public.custom_field_defs d WHERE d.workspace_id = NEW.workspace_id AND d.id = NEW.field_id;
  IF v_role IS NOT TRUE THEN
    RAISE EXCEPTION 'the field of a role default must be a role field' USING ERRCODE = '23514';
  END IF;
  IF v_type = 'user' AND NEW.user_id IS NOT NULL THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('project_role_defaults:' || NEW.project_id || ':' || NEW.field_id, 0));
    IF EXISTS (SELECT 1 FROM public.project_role_defaults r WHERE r.project_id = NEW.project_id AND r.field_id = NEW.field_id AND r.user_id IS NOT NULL AND r.id <> NEW.id) THEN
      RAISE EXCEPTION 'a user field takes at most one default user per project' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER project_role_defaults_check BEFORE INSERT OR UPDATE OF field_id, user_id ON project_role_defaults FOR EACH ROW EXECUTE FUNCTION workflow.trg_project_role_default();

REVOKE ALL ON FUNCTION workflow.trg_team_role_default(), workflow.trg_project_role_default() FROM PUBLIC;

ALTER TABLE team_role_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_role_defaults FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON team_role_defaults USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE project_role_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_role_defaults FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON project_role_defaults USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
REVOKE ALL ON team_role_defaults, project_role_defaults FROM PUBLIC;
GRANT SELECT, INSERT, DELETE ON team_role_defaults TO draqen_app;
GRANT UPDATE (issue_type_id, user_id, sort_key) ON team_role_defaults TO draqen_app;
GRANT SELECT, INSERT, DELETE ON project_role_defaults TO draqen_app;
GRANT UPDATE (user_id, sort_key) ON project_role_defaults TO draqen_app;
