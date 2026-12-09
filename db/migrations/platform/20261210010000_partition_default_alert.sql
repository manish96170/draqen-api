-- +module: platform
-- +phase: expand
-- Owner: F00 (U67 follow-up). The tick-partitions alert raises system.partition_default_used as an instance event (workspace_id NULL) in the outbox.
-- draqen_system may insert only the lag alert (the two insert policies of 20260101000500 pin the type, and migrationlint refuses ALTER and DROP POLICY in
-- an expand file), and it cannot read outbox rows back. So the event is written by ops.raise_partition_default_used(table), a definer function:
--  * it takes the table name and nothing else; the row count and the time come from partition_gate, so a caller cannot forge either; a table with no gate
--    row is refused (22023) and a table whose gate is open writes nothing;
--  * it writes at most one event per table and UTC day (idempotency key system.partition_default_used:{table}:{day}), serialised by an advisory lock;
--  * the row is the instance row of the lag alert (workspace_id NULL, no topic: the event is alarm-only and audited by the audit consumer, F31 addendum).
-- draqen_definer gets INSERT on the outbox and its partitions (every partition carries the grants of its parent) and one INSERT policy limited to this
-- event and no workspace. The privileges are set before the ownership change (the 20260101000758 pattern).
-- +goose Up
GRANT INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_definer;
CREATE POLICY definer_partition_alert_insert ON outbox FOR INSERT TO draqen_definer WITH CHECK (workspace_id IS NULL AND type = 'system.partition_default_used');

CREATE FUNCTION ops.raise_partition_default_used(p_table text) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_rows bigint;
  v_since timestamptz;
  v_now timestamptz := now();
  v_id uuid := gen_random_uuid();
  v_ik text;
  v_day date := (now() AT TIME ZONE 'UTC')::date;
  v_env jsonb;
BEGIN
  IF p_table IS NULL THEN
    RAISE EXCEPTION 'ops.raise_partition_default_used: invalid argument' USING ERRCODE = '22023';
  END IF;
  SELECT g.default_rows, g.flipped_at INTO v_rows, v_since FROM public.partition_gate g WHERE g.parent_table = p_table;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'ops.raise_partition_default_used: no partition_gate row for %', p_table USING ERRCODE = '22023';
  END IF;
  IF v_rows = 0 THEN
    RETURN false;
  END IF;
  v_ik := 'system.partition_default_used:' || p_table || ':' || v_day::text;
  PERFORM pg_advisory_xact_lock(hashtextextended(v_ik, 0));
  IF EXISTS (SELECT 1 FROM public.outbox o WHERE o.workspace_id IS NULL AND o.created_at >= v_day::timestamp AT TIME ZONE 'UTC' AND o.envelope ->> 'idempotency_key' = v_ik) THEN
    RETURN false;
  END IF;
  v_env := jsonb_build_object('schema_version', 1, 'id', v_id, 'type', 'system.partition_default_used', 'workspace_id', '00000000-0000-0000-0000-000000000000'::uuid,
    'entity', jsonb_build_object('type', 'system', 'id', v_id, 'key', NULL, 'version', NULL),
    'actor', jsonb_build_object('type', 'system', 'id', NULL, 'on_behalf_of', NULL), 'occurred_at', v_now, 'sync_id', 0, 'seq', 0, 'chain_id', v_id, 'depth', 0,
    'chain_rules', '[]'::jsonb, 'origin', jsonb_build_object('type', 'scheduler', 'ref_id', NULL, 'client', NULL), 'visibility', 'internal',
    'audience', jsonb_build_object('internal', true),
    'payload', jsonb_build_object('v', 1, 'table', p_table, 'row_count', v_rows, 'oldest_created_at', NULL, 'since', v_since, 'action', 'alarm_only'),
    'idempotency_key', v_ik);
  INSERT INTO public.outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
    VALUES (v_id, v_now, NULL, NULL, 0, 'system.partition_default_used', 'system', v_id, 'none:' || v_id::text, '{}', v_env, v_ik);
  RETURN true;
END
$f$;

REVOKE ALL ON FUNCTION ops.raise_partition_default_used(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.raise_partition_default_used(text) TO draqen_system;

GRANT CREATE ON SCHEMA ops TO draqen_definer;
ALTER FUNCTION ops.raise_partition_default_used(text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
