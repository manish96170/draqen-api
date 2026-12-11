-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 13 and section 8)
-- Immutability triggers (section 8): sla_policy_versions and sla_overrides never change after insert; sla_targets, sla_escalation_steps and the policy_version rows of sla_pause_rules are rewritten
-- as part of a new version, never updated. Workspace-scope pause rules stay mutable (D-sd-12). A deleted parent still removes its rows (the triggers are BEFORE UPDATE only).
-- calendar_has_hours: a deferred constraint trigger that refuses a live, non-24x7 calendar without a calendar_hours row at commit (4.2). The functions are SECURITY INVOKER trigger functions
-- and have no EXECUTE grant (a trigger needs none). Grants: none.
-- +goose Up
CREATE FUNCTION sla.trg_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '23514';
END
$f$;
CREATE FUNCTION sla.trg_immutable_version_rule() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF OLD.scope = 'policy_version' THEN
    RAISE EXCEPTION 'sla_pause_rules of a policy version are immutable' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE FUNCTION sla.trg_calendar_has_hours() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_id uuid;
  v_cal record;
BEGIN
  IF TG_TABLE_NAME = 'calendars' THEN
    v_id := coalesce(NEW.id, OLD.id);
  ELSE
    v_id := coalesce(NEW.calendar_id, OLD.calendar_id);
  END IF;
  SELECT c.is_24x7, c.archived_at INTO v_cal FROM public.calendars c WHERE c.id = v_id;
  IF FOUND AND NOT v_cal.is_24x7 AND v_cal.archived_at IS NULL AND NOT EXISTS (SELECT 1 FROM public.calendar_hours h WHERE h.calendar_id = v_id) THEN
    RAISE EXCEPTION 'calendar % has no business hours', v_id USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE TRIGGER immutable BEFORE UPDATE ON sla_policy_versions FOR EACH ROW EXECUTE FUNCTION sla.trg_immutable();
CREATE TRIGGER immutable BEFORE UPDATE ON sla_overrides FOR EACH ROW EXECUTE FUNCTION sla.trg_immutable();
CREATE TRIGGER immutable BEFORE UPDATE ON sla_targets FOR EACH ROW EXECUTE FUNCTION sla.trg_immutable();
CREATE TRIGGER immutable BEFORE UPDATE ON sla_escalation_steps FOR EACH ROW EXECUTE FUNCTION sla.trg_immutable();
CREATE TRIGGER immutable BEFORE UPDATE ON sla_pause_rules FOR EACH ROW EXECUTE FUNCTION sla.trg_immutable_version_rule();
CREATE CONSTRAINT TRIGGER calendar_has_hours AFTER INSERT OR UPDATE OF is_24x7, archived_at ON calendars DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION sla.trg_calendar_has_hours();
CREATE CONSTRAINT TRIGGER calendar_has_hours AFTER DELETE OR UPDATE OF calendar_id ON calendar_hours DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION sla.trg_calendar_has_hours();
REVOKE ALL ON FUNCTION sla.trg_immutable(), sla.trg_immutable_version_rule(), sla.trg_calendar_has_hours() FROM PUBLIC;
