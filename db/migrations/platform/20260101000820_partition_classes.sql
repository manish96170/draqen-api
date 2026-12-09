-- +module: platform
-- +phase: expand
-- Owner: F00 (U67, data-model/06 DEC-3 and 14.3). The write gate of the partition job. partition_registry already carries class (S, M, L; NOT NULL with a CHECK, U80)
-- and every PART table already has its DEFAULT partition with ENABLE and FORCE ROW LEVEL SECURITY (20260101000100, 20260101000200), so this file adds only the gate:
--  * partition_gate: one row per PART table, default_rows (rows now in its DEFAULT partition) and the derived state (open or block). Instance table, no workspace_id.
--    Read by draqen_app, draqen_worker and draqen_system (a writer fails closed while state is block, internal/platform/partitions Gate.Check); written only by the
--    trigger function below, through draqen_definer.
--  * ops.partition_default_guard(): trigger function on every DEFAULT partition. A row routed to the default partition is counted exactly (no cross-tenant read is
--    needed, a DEFAULT partition has FORCE RLS and no policy) and flips the gate to block; the count falls on delete and the gate clears at zero. Row movement is a delete plus
--    an insert. The trigger only counts: it never refuses a write (the security suite itself routes rows into DEFAULT partitions), writers fail closed through Gate.Check (OPEN: wiring).
--    Triggers do not fire for a superuser running with session_replication_role = replica; the counter is then wrong until the owner corrects it (OPEN).
--  * The counter starts from what the catalog can prove. No role can count the rows of a DEFAULT partition (FORCE RLS, no policy: the owner sees none either), and an
--    expand file may neither DROP a temporary counting policy nor lift FORCE. So a DEFAULT partition whose heap is empty (size 0) starts at 0, and one that holds any page
--    starts blocked with at least one row (the live-tuple statistic when higher): the gate never reads open while rows may exist. A partition that is empty but not yet
--    vacuumed therefore starts blocked; the owner clears it with TRUNCATE (not subject to RLS; the trigger resets the count), which is safe only when it is really empty.
-- A later migration that attaches the trigger to a new DEFAULT partition lends itself EXECUTE for the statement. The function is created by the migration role, its privileges are set, then the ownership moves to draqen_definer (the 20260101000758 pattern). EXECUTE is named for
-- the owner only (a trigger does not need EXECUTE of the writing role). Creating the partitions themselves needs the table owner, so it is not a definer function.
-- +goose Up
CREATE TABLE partition_gate (
  parent_table text PRIMARY KEY,
  default_rows bigint NOT NULL DEFAULT 0 CHECK (default_rows >= 0),
  state text GENERATED ALWAYS AS (CASE WHEN default_rows > 0 THEN 'block' ELSE 'open' END) STORED,
  flipped_at timestamptz NOT NULL DEFAULT now()
);
REVOKE ALL ON partition_gate FROM PUBLIC;
GRANT SELECT ON partition_gate TO draqen_app, draqen_worker, draqen_system;
GRANT SELECT (parent_table, default_rows, flipped_at), UPDATE (default_rows, flipped_at) ON partition_gate TO draqen_definer;
INSERT INTO partition_gate (parent_table, default_rows)
SELECT 'outbox', CASE WHEN pg_relation_size('public.outbox_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.outbox_default'::regclass), 1) END
  UNION ALL SELECT 'change_log', CASE WHEN pg_relation_size('public.change_log_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.change_log_default'::regclass), 1) END
  UNION ALL SELECT 'consumer_inbox', CASE WHEN pg_relation_size('public.consumer_inbox_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.consumer_inbox_default'::regclass), 1) END
  UNION ALL SELECT 'audit_log', CASE WHEN pg_relation_size('public.audit_log_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.audit_log_default'::regclass), 1) END
  UNION ALL SELECT 'audit_payloads', CASE WHEN pg_relation_size('public.audit_payloads_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.audit_payloads_default'::regclass), 1) END;


CREATE FUNCTION ops.partition_default_guard() RETURNS trigger
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_parent text := TG_ARGV[0];
  v_rows bigint;
BEGIN
  IF v_parent IS NULL OR TG_TABLE_NAME <> v_parent || '_default' THEN
    RAISE EXCEPTION 'ops.partition_default_guard: % is not the default partition of %', TG_TABLE_NAME, v_parent USING ERRCODE = '22023';
  END IF;
  IF TG_OP = 'TRUNCATE' THEN
    UPDATE public.partition_gate SET default_rows = 0, flipped_at = now() WHERE parent_table = v_parent AND default_rows > 0;
    RETURN NULL;
  END IF;
  IF TG_OP = 'INSERT' THEN
    UPDATE public.partition_gate SET default_rows = default_rows + 1, flipped_at = CASE WHEN default_rows = 0 THEN now() ELSE flipped_at END
      WHERE parent_table = v_parent RETURNING default_rows INTO v_rows;
  ELSE
    UPDATE public.partition_gate SET default_rows = greatest(default_rows - 1, 0), flipped_at = CASE WHEN default_rows = 1 THEN now() ELSE flipped_at END
      WHERE parent_table = v_parent RETURNING default_rows INTO v_rows;
  END IF;
  IF v_rows IS NULL THEN
    RAISE EXCEPTION 'ops.partition_default_guard: no partition_gate row for %', v_parent USING ERRCODE = '22023';
  END IF;
  RETURN NULL;
END
$f$;
REVOKE ALL ON FUNCTION ops.partition_default_guard() FROM PUBLIC;
-- a trigger needs no EXECUTE of the writing role at fire time; the owner's own entry is named so that the inventory has its one grantee
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO draqen_definer;

CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON outbox_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('outbox');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON outbox_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('outbox');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON change_log_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('change_log');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON change_log_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('change_log');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON consumer_inbox_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('consumer_inbox');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON consumer_inbox_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('consumer_inbox');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON audit_log_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('audit_log');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON audit_log_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('audit_log');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON audit_payloads_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('audit_payloads');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON audit_payloads_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('audit_payloads');

GRANT CREATE ON SCHEMA ops TO draqen_definer;
ALTER FUNCTION ops.partition_default_guard() OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
