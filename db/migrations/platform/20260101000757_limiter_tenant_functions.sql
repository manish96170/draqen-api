-- +module: platform
-- +phase: expand
-- Owner: F00 (U114 redo, decision B46-7). The transaction-only counterpart of ratelimit.PgStore: the api profile has no system pool, so the limiter state of one
-- workspace is merged INSIDE the request transaction of draqen_app through two functions bound to the app.workspace_id setting of that transaction.
--  * ops.limiter_merge (SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_app only): one call merges the leaky-bucket deltas of ONE batch of the context
--    workspace. It does not repeat the bucket arithmetic: it calls ops.limiter_merge_bucket and ops.limiter_read_bucket (the arithmetic and locking of PgStore), with
--    the same workspace-inclusive subject id 'w:<workspace>:<id>', so a bucket written here is the bucket PgStore reads. Nothing is written before every item is checked:
--    an item of another workspace, or without one, is refused (42501) and nothing is written. Work is bounded (64 items per call, 54000 above).
--  * ops.limiter_add_usage (SECURITY INVOKER, EXECUTE for draqen_app only): the same for api_usage_hourly. It runs with the rights and the RLS of draqen_app, so the table
--    policy applies on top of the explicit check.
-- Receipts: one row of idempotency_keys per batch and scope ('ratelimit.merge', 'ratelimit.usage'), written in the same transaction as the effect, so effect and receipt
-- commit or roll back together and a replay counts once. A receipt lives 35 days (the purge job system.idempotency_purge deletes it after expires_at). A UUIDv7 batch id
-- older than 34 days, or dated more than 1 day ahead, is answered 'stale' and never applied: its receipt may be gone, so applying it could count it twice. A batch id
-- reused with other content is answered 'mismatch' and not applied. Conditions that data can cause are answered as an outcome, not raised, because an exception inside a
-- request transaction would abort it; only a call that is wrong in itself (no context, other workspace, malformed input, too many items) raises.
-- Lock order: callers run these functions in their own place of the DEC-2 order, after the domain steps 1 to 7 and BEFORE ops.next_sync_id (step 8); lockorderlint
-- classifies a statement that names either function as the class "limiter" and refuses it after the sync id allocation or before a step of the domain.
-- The context is the app.workspace_id setting, a bug guard and not an authentication boundary (01 3.0.1): the functions are as strong as ws_isolation of any tenant table.
-- The privileges are set before the ownership change: the migration role may not GRANT or REVOKE on a function after it is owned by draqen_definer.
-- +goose Up
GRANT SELECT (workspace_id, credential_ref, scope, key, request_hash), INSERT (workspace_id, credential_ref, scope, key, request_hash, state, applied, expires_at)
  ON idempotency_keys TO draqen_definer;

CREATE FUNCTION ops.limiter_merge(p_batch uuid, p_items jsonb)
RETURNS TABLE (outcome text, idx integer, bucket_level double precision, merged_at timestamptz) LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_hash bytea;
  v_stored bytea;
  v_ms bigint;
  v_replay boolean := false;
  r record;
BEGIN
  IF v_ws IS NULL OR v_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'ops.limiter_merge: no workspace context' USING ERRCODE = '42501';
  END IF;
  IF p_items IS NULL OR jsonb_typeof(p_items) <> 'array' THEN
    RAISE EXCEPTION 'ops.limiter_merge: items must be a json array' USING ERRCODE = '22023';
  END IF;
  IF jsonb_array_length(p_items) > 64 THEN
    RAISE EXCEPTION 'ops.limiter_merge: at most 64 items per call' USING ERRCODE = '54000';
  END IF;
  IF jsonb_array_length(p_items) = 0 THEN
    RETURN;
  END IF;
  PERFORM 1 FROM jsonb_array_elements(p_items) AS e(v) WHERE jsonb_typeof(e.v) <> 'object' OR (e.v->>'w') IS DISTINCT FROM v_ws::text;
  IF FOUND THEN
    RAISE EXCEPTION 'ops.limiter_merge: every item must belong to the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_batch IS NOT NULL THEN
    IF substr(p_batch::text, 15, 1) <> '7' THEN
      RAISE EXCEPTION 'ops.limiter_merge: a batch id must be a UUIDv7' USING ERRCODE = '22023';
    END IF;
    v_ms := ('x' || substr(replace(p_batch::text, '-', ''), 1, 12))::bit(48)::bigint;
    IF v_ms < floor(extract(epoch FROM now() - interval '34 days') * 1000) OR v_ms > floor(extract(epoch FROM now() + interval '1 day') * 1000) THEN
      outcome := 'stale'; idx := -1; bucket_level := NULL; merged_at := NULL;
      RETURN NEXT;
      RETURN;
    END IF;
    v_hash := sha256(convert_to(p_items::text, 'UTF8'));
    INSERT INTO public.idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, state, applied, expires_at)
      VALUES (v_ws, 'system', 'ratelimit.merge', p_batch::text, v_hash, 'completed', true, now() + interval '35 days')
      ON CONFLICT (workspace_id, credential_ref, scope, key) DO NOTHING;
    IF NOT FOUND THEN
      SELECT k.request_hash INTO v_stored FROM public.idempotency_keys k
        WHERE k.workspace_id = v_ws AND k.credential_ref = 'system' AND k.scope = 'ratelimit.merge' AND k.key = p_batch::text;
      IF v_stored IS DISTINCT FROM v_hash THEN
        outcome := 'mismatch'; idx := -1; bucket_level := NULL; merged_at := NULL;
        RETURN NEXT;
        RETURN;
      END IF;
      v_replay := true;
    END IF;
  END IF;
  -- one fixed order (kind, id, dimension) so two calls that share buckets always wait in the same order
  FOR r IN SELECT o::integer AS n, e.v->>'k' AS k, 'w:' || v_ws::text || ':' || (e.v->>'i') AS sid, e.v->>'d' AS d, (e.v->>'c')::double precision AS c, (e.v->>'p')::double precision AS p
      FROM jsonb_array_elements(p_items) WITH ORDINALITY AS e(v, o) ORDER BY (e.v->>'k') COLLATE "C", (e.v->>'i') COLLATE "C", (e.v->>'d') COLLATE "C", o LOOP
    outcome := CASE WHEN v_replay THEN 'replayed' ELSE 'applied' END;
    idx := r.n - 1;
    IF v_replay OR (p_batch IS NULL AND r.c = 0) THEN
      SELECT b.bucket_level, b.read_at INTO bucket_level, merged_at FROM ops.limiter_read_bucket(v_ws, r.k, r.sid, r.d) b;
    ELSE
      SELECT b.bucket_level, b.merged_at INTO bucket_level, merged_at FROM ops.limiter_merge_bucket(v_ws, r.k, r.sid, r.d, r.c, r.p, r.p / 3600) b;
    END IF;
    IF NOT FOUND THEN
      bucket_level := 0; merged_at := NULL;
    END IF;
    RETURN NEXT;
  END LOOP;
END
$f$;

CREATE FUNCTION ops.limiter_add_usage(p_batch uuid, p_rows jsonb)
RETURNS text LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_hash bytea;
  v_stored bytea;
  v_ms bigint;
BEGIN
  IF v_ws IS NULL OR v_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'ops.limiter_add_usage: no workspace context' USING ERRCODE = '42501';
  END IF;
  IF p_rows IS NULL OR jsonb_typeof(p_rows) <> 'array' THEN
    RAISE EXCEPTION 'ops.limiter_add_usage: rows must be a json array' USING ERRCODE = '22023';
  END IF;
  IF jsonb_array_length(p_rows) > 64 THEN
    RAISE EXCEPTION 'ops.limiter_add_usage: at most 64 rows per call' USING ERRCODE = '54000';
  END IF;
  IF jsonb_array_length(p_rows) = 0 THEN
    RETURN 'applied';
  END IF;
  PERFORM 1 FROM jsonb_array_elements(p_rows) AS e(v) WHERE jsonb_typeof(e.v) <> 'object' OR (e.v->>'w') IS DISTINCT FROM v_ws::text;
  IF FOUND THEN
    RAISE EXCEPTION 'ops.limiter_add_usage: every row must belong to the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_batch IS NOT NULL THEN
    IF substr(p_batch::text, 15, 1) <> '7' THEN
      RAISE EXCEPTION 'ops.limiter_add_usage: a batch id must be a UUIDv7' USING ERRCODE = '22023';
    END IF;
    v_ms := ('x' || substr(replace(p_batch::text, '-', ''), 1, 12))::bit(48)::bigint;
    IF v_ms < floor(extract(epoch FROM now() - interval '34 days') * 1000) OR v_ms > floor(extract(epoch FROM now() + interval '1 day') * 1000) THEN
      RETURN 'stale';
    END IF;
    v_hash := sha256(convert_to(p_rows::text, 'UTF8'));
    INSERT INTO public.idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, state, applied, expires_at)
      VALUES (v_ws, 'system', 'ratelimit.usage', p_batch::text, v_hash, 'completed', true, now() + interval '35 days')
      ON CONFLICT (workspace_id, credential_ref, scope, key) DO NOTHING;
    IF NOT FOUND THEN
      SELECT k.request_hash INTO v_stored FROM public.idempotency_keys k
        WHERE k.workspace_id = v_ws AND k.credential_ref = 'system' AND k.scope = 'ratelimit.usage' AND k.key = p_batch::text;
      RETURN CASE WHEN v_stored IS DISTINCT FROM v_hash THEN 'mismatch' ELSE 'replayed' END;
    END IF;
  END IF;
  -- rows of one key merge by sum and max; the key order is the lock order; the integer columns saturate instead of failing
  INSERT INTO public.api_usage_hourly AS u (workspace_id, hour, credential_kind, credential_id, user_id, endpoint, requests, cost, max_cost, throttled, errors)
    SELECT v_ws, (e.v->>'h')::timestamptz, e.v->>'ck', (e.v->>'ci')::uuid, (array_agg((e.v->>'u')::uuid ORDER BY o DESC) FILTER (WHERE e.v->>'u' IS NOT NULL))[1], e.v->>'ep',
      least(2147483647::bigint, sum((e.v->>'rq')::bigint))::int, least(9223372036854775807::numeric, sum((e.v->>'co')::numeric))::bigint,
      least(2147483647::bigint, max((e.v->>'mx')::bigint))::int, least(2147483647::bigint, sum((e.v->>'th')::bigint))::int, least(2147483647::bigint, sum((e.v->>'er')::bigint))::int
    FROM jsonb_array_elements(p_rows) WITH ORDINALITY AS e(v, o)
    GROUP BY (e.v->>'h')::timestamptz, e.v->>'ck', (e.v->>'ci')::uuid, e.v->>'ep'
    ORDER BY (e.v->>'h')::timestamptz, e.v->>'ck', (e.v->>'ci')::uuid, e.v->>'ep'
  ON CONFLICT (workspace_id, hour, credential_kind, credential_id, endpoint) DO UPDATE SET
    requests = least(2147483647::bigint, u.requests::bigint + excluded.requests)::int,
    cost = CASE WHEN u.cost > 9223372036854775807 - excluded.cost THEN 9223372036854775807 ELSE u.cost + excluded.cost END,
    max_cost = greatest(u.max_cost, excluded.max_cost),
    throttled = least(2147483647::bigint, u.throttled::bigint + excluded.throttled)::int,
    errors = least(2147483647::bigint, u.errors::bigint + excluded.errors)::int,
    user_id = coalesce(excluded.user_id, u.user_id);
  RETURN 'applied';
END
$f$;

REVOKE ALL ON FUNCTION ops.limiter_merge(uuid, jsonb) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.limiter_add_usage(uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.limiter_merge(uuid, jsonb) TO draqen_app;
GRANT EXECUTE ON FUNCTION ops.limiter_add_usage(uuid, jsonb) TO draqen_app;

GRANT CREATE ON SCHEMA ops TO draqen_definer;
ALTER FUNCTION ops.limiter_merge(uuid, jsonb) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
