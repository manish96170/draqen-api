-- +module: workflow
-- +phase: expand
-- Owner: F06 (F06-06, RULE-30). An archived workflow must not be bound. The archive service takes the workflow row FOR UPDATE and then counts the bindings; these triggers take the
-- same row FOR KEY SHARE and refuse an archived one, so the two orders serialise: a binding that commits first is counted by the archive (which waited for it), and a binding that
-- starts after the archive waits for it and then sees archived_at (workflow_archived, SQLSTATE 23514). The checks run on INSERT and when the reference changes only. Functions are
-- invoker rights (draqen_app has SELECT and a column UPDATE grant on workflows, which FOR KEY SHARE needs), like trg_status_guard. The triggers sit on tables of config and identity
-- because the foreign keys into workflows (deferred_fks) already do; neither module's files are edited.
-- +goose Up
CREATE FUNCTION workflow.trg_binding_live_workflow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_archived timestamptz;
BEGIN
  IF NEW.workflow_id IS NULL OR (TG_OP = 'UPDATE' AND NEW.workflow_id IS NOT DISTINCT FROM OLD.workflow_id) THEN
    RETURN NEW;
  END IF;
  SELECT w.archived_at INTO v_archived FROM public.workflows w WHERE w.workspace_id = NEW.workspace_id AND w.id = NEW.workflow_id FOR KEY SHARE;
  IF FOUND AND v_archived IS NOT NULL THEN
    RAISE EXCEPTION 'workflow_archived' USING ERRCODE = '23514', DETAIL = 'an archived workflow cannot be bound to a team or an issue type';
  END IF;
  RETURN NEW;
END
$f$;
CREATE FUNCTION workflow.trg_team_live_workflow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_archived timestamptz;
BEGIN
  IF NEW.default_workflow_id IS NULL OR (TG_OP = 'UPDATE' AND NEW.default_workflow_id IS NOT DISTINCT FROM OLD.default_workflow_id) THEN
    RETURN NEW;
  END IF;
  SELECT w.archived_at INTO v_archived FROM public.workflows w WHERE w.workspace_id = NEW.workspace_id AND w.id = NEW.default_workflow_id FOR KEY SHARE;
  IF FOUND AND v_archived IS NOT NULL THEN
    RAISE EXCEPTION 'workflow_archived' USING ERRCODE = '23514', DETAIL = 'an archived workflow cannot be bound to a team or an issue type';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER team_issue_types_live_workflow BEFORE INSERT OR UPDATE OF workflow_id ON team_issue_types FOR EACH ROW EXECUTE FUNCTION workflow.trg_binding_live_workflow();
CREATE TRIGGER teams_live_workflow BEFORE INSERT OR UPDATE OF default_workflow_id ON teams FOR EACH ROW EXECUTE FUNCTION workflow.trg_team_live_workflow();
REVOKE ALL ON FUNCTION workflow.trg_binding_live_workflow() FROM PUBLIC;
REVOKE ALL ON FUNCTION workflow.trg_team_live_workflow() FROM PUBLIC;
