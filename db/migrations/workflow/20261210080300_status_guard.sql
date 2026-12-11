-- +module: workflow
-- +phase: expand
-- Owner: F06 (F06-01, owner decision Q4; data-model 02 section 3.6.4 and 03 section 3.6). Replaces the F04-U50 stub of issues.trg_status_guard() with the workflow check. The
-- merged issues file is not edited: the trigger issues_status_guard (BEFORE INSERT OR UPDATE OF status_id, status_category, team_id, issue_type_id) keeps pointing at the same
-- function, so CREATE OR REPLACE here swaps the body. The function stays in schema issues and keeps its owner and its REVOKE; the module order puts workflow after issues.
-- On INSERT and on an UPDATE that changes status_id, team_id or issue_type_id the guard: loads statuses (workflow_id, category, deleted_at) FOR KEY SHARE (lock order step 2 of
-- data-model 02 3.1: the final status-deletion transaction takes FOR UPDATE and so waits for, or is waited for by, this write); rejects a missing or soft-deleted status
-- (status_not_in_workflow, SQLSTATE 23514); requires statuses.workflow_id = team_issue_types.workflow_id for (team_id, issue_type_id) with the type enabled (otherwise
-- status_not_in_workflow); and sets status_category from the status. The started_at, completed_at and canceled_at stamps then follow the category exactly as in the stub (RULE-13).
-- A row without a workspace is not checked (NOT NULL and row level security refuse it with their own errors). An UPDATE that changes only status_category (the recompute job) is not re-checked and keeps the stub stamps. During a workflow rebind both the old and the new workflow are valid
-- for the type: that is F06-41 (statuslock), not this unit; here the single bound workflow is required.
-- +goose Up
CREATE OR REPLACE FUNCTION issues.trg_status_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_wf uuid;
  v_cat text;
  v_deleted timestamptz;
  v_bound uuid;
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'INSERT' OR NEW.status_id IS DISTINCT FROM OLD.status_id OR NEW.team_id IS DISTINCT FROM OLD.team_id OR NEW.issue_type_id IS DISTINCT FROM OLD.issue_type_id THEN
    SELECT s.workflow_id, s.category, s.deleted_at INTO v_wf, v_cat, v_deleted FROM public.statuses s WHERE s.workspace_id = NEW.workspace_id AND s.id = NEW.status_id FOR KEY SHARE;
    IF NOT FOUND OR v_deleted IS NOT NULL THEN
      RAISE EXCEPTION 'status_not_in_workflow' USING ERRCODE = '23514', DETAIL = 'the status does not exist or is deleted';
    END IF;
    SELECT t.workflow_id INTO v_bound FROM public.team_issue_types t WHERE t.team_id = NEW.team_id AND t.issue_type_id = NEW.issue_type_id AND t.enabled;
    IF v_bound IS DISTINCT FROM v_wf THEN
      RAISE EXCEPTION 'status_not_in_workflow' USING ERRCODE = '23514', DETAIL = 'the status is not in the workflow of the issue type in the team, or the type is not enabled';
    END IF;
    NEW.status_category := v_cat;
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.status_category IS NOT DISTINCT FROM OLD.status_category THEN
    RETURN NEW;
  END IF;
  IF NEW.status_category = 'started' AND NEW.started_at IS NULL THEN
    NEW.started_at := now();
  END IF;
  IF NEW.status_category = 'completed' THEN
    IF NEW.completed_at IS NULL OR (TG_OP = 'UPDATE' AND NEW.completed_at IS NOT DISTINCT FROM OLD.completed_at) THEN
      NEW.completed_at := now();
    END IF;
  ELSE
    NEW.completed_at := NULL;
  END IF;
  IF NEW.status_category = 'canceled' THEN
    IF NEW.canceled_at IS NULL OR (TG_OP = 'UPDATE' AND NEW.canceled_at IS NOT DISTINCT FROM OLD.canceled_at) THEN
      NEW.canceled_at := now();
    END IF;
  ELSE
    NEW.canceled_at := NULL;
  END IF;
  RETURN NEW;
END
$f$;
REVOKE ALL ON FUNCTION issues.trg_status_guard() FROM PUBLIC;
