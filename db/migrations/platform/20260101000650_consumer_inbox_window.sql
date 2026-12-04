-- +module: platform
-- +phase: expand
-- Owner: F00 (U85, data-model/06 DEC-3). The claim window of ops.claim_consumer_inbox goes from 24 to 48 hours: consumer_inbox is retained for
-- 2 days, so a redelivery of a claim newer than 48 hours must still be a duplicate (the window is exclusive: a claim exactly 48 hours old is outside it, like the retention drop rule range_to <= now() - 48 hours) (with 24 hours a redelivery 36 hours later was treated as first).
-- The window never exceeds the retention. The function is owned by draqen_definer (20260101000520), so the migration role (SET-only member) can
-- replace it only as that role: the same SET LOCAL ROLE window as U66 (20260101000610), with CREATE on schema ops lent for it and taken back.
-- CREATE OR REPLACE keeps the owner and the signature; the grant block is repeated in the window (EXECUTE for draqen_app only, nothing for PUBLIC).
-- The system path of internal/platform/events/inbox.go (instance claims, no definer function) carries the same constant and changes with this file.
-- Deploy order (relay contract, U85-R1-01): the binary that accepts both reviewed bodies (24 h of 520 and 48 h of 650) is rolled out before this migration;
-- a binary older than that pins the 24 h body only and refuses to start on the migrated schema, so a rollback below that release needs this migration undone first.
-- +goose Up
GRANT CREATE ON SCHEMA ops TO draqen_definer;
SET LOCAL ROLE draqen_definer;
CREATE OR REPLACE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_n bigint;
BEGIN
  IF v_ws IS NULL OR v_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'ops.claim_consumer_inbox: no workspace context' USING ERRCODE = '42501';
  END IF;
  IF p_consumer IS NULL OR p_consumer = '' OR char_length(p_consumer) > 200 OR p_event IS NULL THEN
    RAISE EXCEPTION 'ops.claim_consumer_inbox: a consumer name and an event id are required' USING ERRCODE = '22023';
  END IF;
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'ops.claim_consumer_inbox: the claim needs a READ COMMITTED transaction' USING ERRCODE = '25000';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('inbox:' || p_consumer || ':' || p_event::text, 0));
  INSERT INTO public.consumer_inbox (consumer, event_id, workspace_id)
    SELECT p_consumer, p_event, v_ws
    WHERE NOT EXISTS (SELECT 1 FROM public.consumer_inbox i WHERE i.workspace_id = v_ws AND i.consumer = p_consumer AND i.event_id = p_event AND i.processed_at > now() - interval '48 hours');
  GET DIAGNOSTICS v_n = ROW_COUNT;
  RETURN v_n = 1;
END
$f$;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
