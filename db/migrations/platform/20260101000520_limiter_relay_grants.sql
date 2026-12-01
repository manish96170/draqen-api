-- +module: platform
-- +phase: expand
-- Owner: F00 (U58 follow-up, decisions D3 and D4). Narrow definer interfaces instead of direct table access:
--  * D3 limiter: draqen_system loses every privilege and the system_buckets policy on rate_limit_buckets; the limiter reaches one bucket at a time through
--    ops.limiter_merge_bucket and ops.limiter_read_bucket (owner draqen_definer, EXECUTE for draqen_system only).
--  * D4 relay: the system role keeps marking (column-limited UPDATE of relayed_at, attempts, next_attempt_at, unchanged). draqen_app never reads outbox or
--    consumer_inbox directly: a tenant envelope is read through ops.read_outbox_envelope and an inbox claim is made through ops.claim_consumer_inbox, both
--    bound to the workspace of app.set_context (the same GUC every tenant policy uses). Partition privileges are unchanged (granted like the parent, U29 M08):
--    a child has FORCE RLS and no policy of its own, so a direct grant on it reaches no row. The definer grants below follow the same rule.
-- The privileges are set before the ownership change: the migration role may not GRANT or REVOKE on a function after it is owned by draqen_definer.
-- +goose Up
-- The system_buckets policy (TO draqen_system) stays in the catalogue: migrationlint refuses DROP and ALTER POLICY in an expand file and a contract file
-- is gated by a release. It is inert, a policy grants no access without a table privilege, and the privileges go here. A contract migration drops it.
REVOKE ALL ON rate_limit_buckets FROM draqen_system;
CREATE POLICY limiter_definer ON rate_limit_buckets FOR ALL TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at),
  INSERT (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at),
  UPDATE (level, capacity, leak_per_s, updated_at) ON rate_limit_buckets TO draqen_definer;

-- the tenant envelope of one outbox row: policy and function both require the row's workspace to be the workspace of the caller's context
CREATE POLICY definer_tenant_envelope ON outbox FOR SELECT TO draqen_definer
  USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (topics) ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_definer;

-- the claim reads and writes the inbox rows of the context workspace (ws_isolation applies to the definer too)
GRANT SELECT (consumer, event_id, workspace_id, processed_at), INSERT (consumer, event_id, workspace_id) ON consumer_inbox, consumer_inbox_default, consumer_inbox_2026_11_22, consumer_inbox_2026_11_23, consumer_inbox_2026_11_24, consumer_inbox_2026_11_25, consumer_inbox_2026_11_26, consumer_inbox_2026_11_27, consumer_inbox_2026_11_28, consumer_inbox_2026_11_29, consumer_inbox_2026_11_30, consumer_inbox_2026_12_01, consumer_inbox_2026_12_02, consumer_inbox_2026_12_03, consumer_inbox_2026_12_04, consumer_inbox_2026_12_05, consumer_inbox_2026_12_06, consumer_inbox_2026_12_07, consumer_inbox_2026_12_08, consumer_inbox_2026_12_09, consumer_inbox_2026_12_10, consumer_inbox_2026_12_11, consumer_inbox_2026_12_12, consumer_inbox_2026_12_13, consumer_inbox_2026_12_14, consumer_inbox_2026_12_15, consumer_inbox_2026_12_16, consumer_inbox_2026_12_17, consumer_inbox_2026_12_18, consumer_inbox_2026_12_19, consumer_inbox_2026_12_20, consumer_inbox_2026_12_21, consumer_inbox_2026_12_22, consumer_inbox_2026_12_23 TO draqen_definer;

-- ops.limiter_merge_bucket: level = max(0, level - leak x dt) + cost at the database clock (read after the row exists and is locked, updated_at never moves back), for the one bucket (kind, id, dimension) of the workspace
-- (NULL or the nil uuid: a global bucket). The primary key has no workspace, so a key held by another workspace is refused (23505) and left untouched.
CREATE FUNCTION ops.limiter_merge_bucket(p_workspace uuid, p_kind text, p_id text, p_dim text, p_cost double precision, p_capacity double precision, p_leak_per_s double precision)
RETURNS TABLE (bucket_level double precision, merged_at timestamptz) LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(p_workspace, '00000000-0000-0000-0000-000000000000'::uuid);
  v_now timestamptz;
  v_level double precision;
  v_at timestamptz;
  v_owner uuid;
  v_locked boolean := false;
  v_try int;
BEGIN
  IF p_kind IS NULL OR p_kind NOT IN ('user', 'app_user', 'oauth_app', 'workspace_aggregate', 'ip', 'ui', 'identifier')
    OR p_id IS NULL OR p_id = '' OR char_length(p_id) > 256 OR p_dim IS NULL OR p_dim = '' OR char_length(p_dim) > 128
    OR p_cost IS NULL OR NOT (abs(p_cost) <= 1e9) OR p_capacity IS NULL OR NOT (p_capacity > 0 AND p_capacity <= 1e9)
    OR p_leak_per_s IS NULL OR NOT (p_leak_per_s >= 0 AND p_leak_per_s <= 1e9) THEN
    RAISE EXCEPTION 'ops.limiter_merge_bucket: invalid bucket key or value' USING ERRCODE = '22023';
  END IF;
  -- Lock a row that exists, then read the clock. ON CONFLICT DO NOTHING locks nothing and waits only for an in-flight insert, so the row can be deleted before
  -- the lock: try again until a row is really locked. The refusal for another workspace's key is decided from the locked row, never from "no row found".
  FOR v_try IN 1..5 LOOP
    INSERT INTO public.rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at)
    VALUES (p_kind, p_id, p_dim, v_ws, 0, p_capacity, p_leak_per_s, clock_timestamp())
    ON CONFLICT (subject_kind, subject_id, dimension) DO NOTHING;
    SELECT k.workspace_id INTO v_owner FROM public.rate_limit_buckets k WHERE k.subject_kind = p_kind AND k.subject_id = p_id AND k.dimension = p_dim FOR UPDATE;
    v_locked := FOUND;
    EXIT WHEN v_locked;
  END LOOP;
  IF NOT v_locked THEN
    RAISE EXCEPTION 'ops.limiter_merge_bucket: the bucket kept changing, retry' USING ERRCODE = '40001';
  END IF;
  v_now := clock_timestamp();
  IF v_owner IS DISTINCT FROM v_ws THEN
    RAISE EXCEPTION 'ops.limiter_merge_bucket: the bucket key belongs to another workspace' USING ERRCODE = '23505';
  END IF;
  UPDATE public.rate_limit_buckets AS b
    SET level = least(1e12, greatest(0, greatest(0, b.level - p_leak_per_s * greatest(0, extract(epoch FROM v_now - b.updated_at))) + p_cost)),
        capacity = p_capacity, leak_per_s = p_leak_per_s, updated_at = greatest(b.updated_at, v_now)
    WHERE b.subject_kind = p_kind AND b.subject_id = p_id AND b.dimension = p_dim
  RETURNING b.level, b.updated_at INTO v_level, v_at;
  RETURN QUERY SELECT v_level, v_at;
END
$f$;

-- ops.limiter_read_bucket: the leaked level of one bucket now (a cold bucket's lease), no row when the key does not exist for that workspace.
CREATE FUNCTION ops.limiter_read_bucket(p_workspace uuid, p_kind text, p_id text, p_dim text)
RETURNS TABLE (bucket_level double precision, read_at timestamptz) LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(p_workspace, '00000000-0000-0000-0000-000000000000'::uuid);
BEGIN
  IF p_kind IS NULL OR p_kind NOT IN ('user', 'app_user', 'oauth_app', 'workspace_aggregate', 'ip', 'ui', 'identifier')
    OR p_id IS NULL OR p_id = '' OR char_length(p_id) > 256 OR p_dim IS NULL OR p_dim = '' OR char_length(p_dim) > 128 THEN
    RAISE EXCEPTION 'ops.limiter_read_bucket: invalid bucket key' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT greatest(0, b.level - b.leak_per_s * greatest(0, extract(epoch FROM clock_timestamp() - b.updated_at)))::double precision, clock_timestamp()
    FROM public.rate_limit_buckets b WHERE b.subject_kind = p_kind AND b.subject_id = p_id AND b.dimension = p_dim AND b.workspace_id IS NOT DISTINCT FROM v_ws;
END
$f$;

-- ops.read_outbox_envelope: the envelope and topics of one outbox row of the workspace of the caller's context; any other row returns nothing.
-- The context is the app.workspace_id setting, a bug guard and not an authentication boundary (data-model 01 3.0.1): a session that sets it itself reads the
-- envelopes of that workspace, exactly what the ws_isolation policy of every tenant table already allows it. No row of another workspace is ever returned.
-- Authenticated tenant binding (for example a signed per-connection context) is a proposal awaiting the owner, not part of this migration.
CREATE FUNCTION ops.read_outbox_envelope(p_id uuid, p_at timestamptz)
RETURNS TABLE (envelope jsonb, topics text[]) LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
BEGIN
  IF v_ws IS NULL OR v_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'ops.read_outbox_envelope: no workspace context' USING ERRCODE = '42501';
  END IF;
  RETURN QUERY SELECT o.envelope, o.topics FROM public.outbox o WHERE o.id = p_id AND o.created_at = p_at AND o.workspace_id = v_ws;
END
$f$;

-- ops.claim_consumer_inbox: the idempotent claim of (consumer, event) for the context workspace. The primary key contains processed_at, so a conflict clause
-- cannot dedupe: the claim takes a transaction lock on (consumer, event) and then inserts only when no claim of the last 24 hours exists. READ COMMITTED is
-- required so that a claim committed while this one waited is seen. The workspace is the app.workspace_id setting: a bug guard, not an authentication
-- boundary (01 3.0.1), like ws_isolation. A session that forges it claims for that workspace only.
CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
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
    WHERE NOT EXISTS (SELECT 1 FROM public.consumer_inbox i WHERE i.workspace_id = v_ws AND i.consumer = p_consumer AND i.event_id = p_event AND i.processed_at > now() - interval '24 hours');
  GET DIAGNOSTICS v_n = ROW_COUNT;
  RETURN v_n = 1;
END
$f$;

REVOKE ALL ON FUNCTION ops.limiter_merge_bucket(uuid, text, text, text, double precision, double precision, double precision) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.limiter_read_bucket(uuid, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.limiter_merge_bucket(uuid, text, text, text, double precision, double precision, double precision) TO draqen_system;
GRANT EXECUTE ON FUNCTION ops.limiter_read_bucket(uuid, text, text, text) TO draqen_system;
GRANT EXECUTE ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) TO draqen_app;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;

GRANT CREATE ON SCHEMA ops TO draqen_definer;
ALTER FUNCTION ops.limiter_merge_bucket(uuid, text, text, text, double precision, double precision, double precision) OWNER TO draqen_definer;
ALTER FUNCTION ops.limiter_read_bucket(uuid, text, text, text) OWNER TO draqen_definer;
ALTER FUNCTION ops.read_outbox_envelope(uuid, timestamptz) OWNER TO draqen_definer;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
