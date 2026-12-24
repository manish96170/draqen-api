-- +module: billing
-- +phase: expand
-- Owner: F25 (unit F25-U05-pg, owner decision B96 option A: one SECURITY DEFINER function per privileged operation). The Postgres adapter of billing.SeatStore.
-- billing_events and seat_snapshots are read-only for draqen_app (20260101000730) and unreadable for draqen_worker, the login of the worker process. The seat ledger is written
-- by the worker (member event consumer, snapshot and true-up jobs), so each write and each read it needs is one function of schema billing. Common rules of all eight:
--  * SECURITY DEFINER, owner draqen_definer (NOLOGIN), SET search_path = pg_catalog, pg_temp, every object schema-qualified, no dynamic SQL, typed arguments, EXECUTE for draqen_worker only
--    (revoked from PUBLIC, no grant to draqen_app or draqen_system);
--  * the workspace argument must be non-null and equal the context workspace (app.workspace_id, set by app.set_context in the caller's transaction), else 42501. RLS (ws_isolation) still
--    applies to the definer, so a function can never see or write another workspace even if the check were missed;
--  * the definer holds column grants only: SELECT and INSERT on billing_events (no DELETE, no UPDATE except status and external_ref), SELECT, INSERT and UPDATE of the count columns on
--    seat_snapshots. No policy is added: the existing ws_isolation policy is the only one.
-- Ledger rules. seat_ledger_begin takes the per-workspace transaction advisory lock (held to commit), reports whether the idempotency key exists and returns the head (the row with the
-- greatest created_at, id; created_at is set with clock_timestamp() inside the lock, so it is monotonic per workspace). seat_ledger_append takes the same lock again (re-entrant),
-- requires the head to still be the one the caller read (40001 otherwise), requires seats_after = head seats_after + delta, restricts kind and status to the seat ledger vocabulary and
-- inserts one row; a repeated key is a unique violation (23505). seat_ledger_settle moves ONE pending trueup_computed row to applied (external_ref required) or skipped, once; repeating the
-- same settlement is a no-op, a different one is refused. Seat quantities travel as bigint hundredths of a seat (billing.Seats), converted to numeric(10,2) inside.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS billing;
REVOKE ALL ON SCHEMA billing FROM PUBLIC;
GRANT USAGE ON SCHEMA billing TO draqen_worker, draqen_definer;

GRANT SELECT (id, workspace_id, kind, occurred_at, user_id, member_type, delta_seats, seats_after, plan_key, unit_price_cents, currency, amount_cents, period_start, period_end,
  status, external_ref, source_event_id, idempotency_key, created_at) ON billing_events TO draqen_definer;
GRANT INSERT (id, workspace_id, kind, occurred_at, user_id, member_type, delta_seats, seats_after, plan_key, unit_price_cents, currency, amount_cents, period_start, period_end,
  status, source_event_id, idempotency_key, created_at) ON billing_events TO draqen_definer;
GRANT UPDATE (status, external_ref) ON billing_events TO draqen_definer;
GRANT SELECT (workspace_id, day, internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, seat_weights, peak_billable_seats) ON seat_snapshots TO draqen_definer;
GRANT INSERT (workspace_id, day, internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, seat_weights, peak_billable_seats) ON seat_snapshots TO draqen_definer;
GRANT UPDATE (internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, seat_weights, peak_billable_seats) ON seat_snapshots TO draqen_definer;

CREATE FUNCTION billing.seat_ledger_begin(p_ws uuid, p_key text) RETURNS TABLE (r_existing boolean, r_head_id uuid, r_head_after bigint)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_ledger_begin: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_key IS NULL OR p_key = '' OR char_length(p_key) > 200 THEN
    RAISE EXCEPTION 'billing.seat_ledger_begin: invalid key' USING ERRCODE = '22023';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('billing.seat_ledger:' || p_ws::text, 0));
  r_existing := EXISTS (SELECT 1 FROM public.billing_events e WHERE e.workspace_id = p_ws AND e.idempotency_key = p_key);
  SELECT e.id, (e.seats_after * 100)::bigint INTO r_head_id, r_head_after
    FROM public.billing_events e WHERE e.workspace_id = p_ws ORDER BY e.created_at DESC, e.id DESC LIMIT 1;
  r_head_after := coalesce(r_head_after, 0);
  RETURN NEXT;
END
$f$;

CREATE FUNCTION billing.seat_ledger_append(p_ws uuid, p_expect_head uuid, p_id uuid, p_key text, p_kind text, p_occurred_at timestamptz, p_user uuid, p_member_type text,
  p_delta bigint, p_after bigint, p_plan_key text, p_unit_cents bigint, p_currency text, p_amount_cents bigint, p_period_start date, p_period_end date, p_status text, p_source_event uuid)
RETURNS void LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_head_id uuid;
  v_head_after bigint;
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_ledger_append: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_id IS NULL OR p_key IS NULL OR p_key = '' OR char_length(p_key) > 200 OR p_occurred_at IS NULL OR p_delta IS NULL OR p_after IS NULL OR p_after < 0 OR p_plan_key IS NULL
    OR p_kind IS NULL OR p_kind NOT IN ('seat_added', 'seat_removed', 'seat_suspended', 'seat_reactivated', 'policy_changed', 'trueup_computed', 'trueup_applied')
    OR p_status IS NULL OR p_status NOT IN ('pending', 'applied', 'skipped')
    OR (p_kind <> 'trueup_computed' AND p_status <> 'applied') OR (p_kind = 'trueup_computed' AND p_status = 'applied')
    OR (p_member_type IS NOT NULL AND p_member_type NOT IN ('internal', 'customer', 'guest'))
    OR (p_unit_cents IS NOT NULL AND (p_unit_cents < 0 OR p_unit_cents > 2147483647)) OR (p_currency IS NOT NULL AND char_length(p_currency) <> 3) THEN
    RAISE EXCEPTION 'billing.seat_ledger_append: invalid argument' USING ERRCODE = '22023';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('billing.seat_ledger:' || p_ws::text, 0));
  SELECT e.id, (e.seats_after * 100)::bigint INTO v_head_id, v_head_after
    FROM public.billing_events e WHERE e.workspace_id = p_ws ORDER BY e.created_at DESC, e.id DESC LIMIT 1;
  IF v_head_id IS DISTINCT FROM p_expect_head THEN
    RAISE EXCEPTION 'billing.seat_ledger_append: the ledger head moved' USING ERRCODE = '40001';
  END IF;
  IF p_after <> coalesce(v_head_after, 0) + p_delta THEN
    RAISE EXCEPTION 'billing.seat_ledger_append: seats_after is not head plus delta' USING ERRCODE = '22023';
  END IF;
  INSERT INTO public.billing_events (id, workspace_id, kind, occurred_at, user_id, member_type, delta_seats, seats_after, plan_key, unit_price_cents, currency, amount_cents,
      period_start, period_end, status, source_event_id, idempotency_key, created_at)
    VALUES (p_id, p_ws, p_kind, p_occurred_at, p_user, p_member_type, p_delta::numeric / 100, p_after::numeric / 100, p_plan_key, p_unit_cents::int, p_currency, p_amount_cents,
      p_period_start, p_period_end, p_status, p_source_event, p_key, clock_timestamp());
END
$f$;

CREATE FUNCTION billing.seat_ledger_by_key(p_ws uuid, p_key text) RETURNS TABLE (r_id uuid, r_user uuid, r_source uuid, r_kind text, r_member_type text, r_plan_key text, r_status text,
  r_key text, r_currency text, r_external_ref text, r_occurred_at timestamptz, r_delta bigint, r_after bigint, r_unit_cents int, r_amount_cents bigint, r_period_start date, r_period_end date)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_ledger_by_key: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_key IS NULL OR p_key = '' OR char_length(p_key) > 200 THEN
    RAISE EXCEPTION 'billing.seat_ledger_by_key: invalid key' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT e.id, e.user_id, e.source_event_id, e.kind, e.member_type, e.plan_key, e.status, e.idempotency_key, e.currency, e.external_ref, e.occurred_at,
      (e.delta_seats * 100)::bigint, (e.seats_after * 100)::bigint, e.unit_price_cents, e.amount_cents, e.period_start, e.period_end
    FROM public.billing_events e WHERE e.workspace_id = p_ws AND e.idempotency_key = p_key;
END
$f$;

CREATE FUNCTION billing.seat_ledger_head(p_ws uuid) RETURNS TABLE (r_head_id uuid, r_head_after bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_ledger_head: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  RETURN QUERY SELECT e.id, (e.seats_after * 100)::bigint FROM public.billing_events e WHERE e.workspace_id = p_ws ORDER BY e.created_at DESC, e.id DESC LIMIT 1;
END
$f$;

CREATE FUNCTION billing.seat_peak_between(p_ws uuid, p_from timestamptz, p_to timestamptz) RETURNS bigint
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_peak bigint;
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_peak_between: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_from IS NULL OR p_to IS NULL THEN
    RAISE EXCEPTION 'billing.seat_peak_between: invalid range' USING ERRCODE = '22023';
  END IF;
  SELECT coalesce((max(e.seats_after) * 100)::bigint, 0) INTO v_peak FROM public.billing_events e
    WHERE e.workspace_id = p_ws AND e.occurred_at >= p_from AND e.occurred_at < p_to AND e.kind IN ('seat_added', 'seat_removed', 'seat_suspended', 'seat_reactivated');
  RETURN v_peak;
END
$f$;

CREATE FUNCTION billing.seat_snapshot_put(p_ws uuid, p_day date, p_internal int, p_customer int, p_guest int, p_suspended int, p_excluded int, p_billable bigint, p_peak bigint,
  p_policy text, p_weights jsonb, p_policy_changed boolean) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_snapshot_put: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_day IS NULL OR p_internal IS NULL OR p_internal < 0 OR p_customer IS NULL OR p_customer < 0 OR p_guest IS NULL OR p_guest < 0 OR p_suspended IS NULL OR p_suspended < 0
    OR p_excluded IS NULL OR p_excluded < 0 OR p_billable IS NULL OR p_billable < 0 OR p_peak IS NULL OR p_peak < 0 OR p_policy_changed IS NULL
    OR p_policy IS NULL OR p_policy NOT IN ('all_active_humans', 'internal_only', 'weighted') OR (p_weights IS NOT NULL AND jsonb_typeof(p_weights) <> 'object') THEN
    RAISE EXCEPTION 'billing.seat_snapshot_put: invalid argument' USING ERRCODE = '22023';
  END IF;
  INSERT INTO public.seat_snapshots AS s (workspace_id, day, internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, seat_weights,
      peak_billable_seats)
    VALUES (p_ws, p_day, p_internal, p_customer, p_guest, p_suspended, p_excluded, p_billable::numeric / 100, p_policy, p_weights, p_peak::numeric / 100)
    ON CONFLICT (workspace_id, day) DO UPDATE SET internal_count = excluded.internal_count, customer_count = excluded.customer_count, guest_count = excluded.guest_count,
      suspended_count = excluded.suspended_count, excluded_count = excluded.excluded_count, billable_seats = excluded.billable_seats, seat_policy = excluded.seat_policy,
      seat_weights = excluded.seat_weights,
      peak_billable_seats = CASE WHEN p_policy_changed THEN excluded.peak_billable_seats ELSE greatest(s.peak_billable_seats, excluded.peak_billable_seats) END;
END
$f$;

CREATE FUNCTION billing.seat_snapshots_between(p_ws uuid, p_from date, p_to date) RETURNS TABLE (r_day date, r_billable bigint, r_peak bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_snapshots_between: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_from IS NULL OR p_to IS NULL OR p_to < p_from OR p_to - p_from > 400 THEN
    RAISE EXCEPTION 'billing.seat_snapshots_between: invalid range' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT s.day, (s.billable_seats * 100)::bigint, (s.peak_billable_seats * 100)::bigint FROM public.seat_snapshots s
    WHERE s.workspace_id = p_ws AND s.day >= p_from AND s.day <= p_to ORDER BY s.day;
END
$f$;

CREATE FUNCTION billing.seat_trueup_settle(p_ws uuid, p_key text, p_status text, p_ref text) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_status text;
  v_ref text;
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'billing.seat_trueup_settle: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_key IS NULL OR p_key = '' OR char_length(p_key) > 200 OR p_status IS NULL OR p_status NOT IN ('applied', 'skipped')
    OR (p_status = 'applied' AND (p_ref IS NULL OR p_ref = '' OR char_length(p_ref) > 200)) OR (p_status = 'skipped' AND p_ref IS NOT NULL AND p_ref <> '') THEN
    RAISE EXCEPTION 'billing.seat_trueup_settle: invalid argument' USING ERRCODE = '22023';
  END IF;
  UPDATE public.billing_events e SET status = p_status, external_ref = nullif(p_ref, '')
    WHERE e.workspace_id = p_ws AND e.idempotency_key = p_key AND e.kind = 'trueup_computed' AND e.status = 'pending';
  IF FOUND THEN
    RETURN;
  END IF;
  SELECT e.status, e.external_ref INTO v_status, v_ref FROM public.billing_events e WHERE e.workspace_id = p_ws AND e.idempotency_key = p_key AND e.kind = 'trueup_computed';
  IF NOT FOUND OR v_status <> p_status OR v_ref IS DISTINCT FROM nullif(p_ref, '') THEN
    RAISE EXCEPTION 'billing.seat_trueup_settle: no pending true-up row of this key' USING ERRCODE = '22023';
  END IF;
END
$f$;

REVOKE ALL ON FUNCTION billing.seat_ledger_begin(uuid, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_ledger_append(uuid, uuid, uuid, text, text, timestamptz, uuid, text, bigint, bigint, text, bigint, text, bigint, date, date, text, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_ledger_by_key(uuid, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_ledger_head(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_peak_between(uuid, timestamptz, timestamptz) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_snapshot_put(uuid, date, int, int, int, int, int, bigint, bigint, text, jsonb, boolean) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_snapshots_between(uuid, date, date) FROM PUBLIC;
REVOKE ALL ON FUNCTION billing.seat_trueup_settle(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION billing.seat_ledger_begin(uuid, text) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_ledger_append(uuid, uuid, uuid, text, text, timestamptz, uuid, text, bigint, bigint, text, bigint, text, bigint, date, date, text, uuid) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_ledger_by_key(uuid, text) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_ledger_head(uuid) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_peak_between(uuid, timestamptz, timestamptz) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_snapshot_put(uuid, date, int, int, int, int, int, bigint, bigint, text, jsonb, boolean) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_snapshots_between(uuid, date, date) TO draqen_worker;
GRANT EXECUTE ON FUNCTION billing.seat_trueup_settle(uuid, text, text, text) TO draqen_worker;

GRANT CREATE ON SCHEMA billing TO draqen_definer;
ALTER FUNCTION billing.seat_ledger_begin(uuid, text) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_ledger_append(uuid, uuid, uuid, text, text, timestamptz, uuid, text, bigint, bigint, text, bigint, text, bigint, date, date, text, uuid) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_ledger_by_key(uuid, text) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_ledger_head(uuid) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_peak_between(uuid, timestamptz, timestamptz) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_snapshot_put(uuid, date, int, int, int, int, int, bigint, bigint, text, jsonb, boolean) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_snapshots_between(uuid, date, date) OWNER TO draqen_definer;
ALTER FUNCTION billing.seat_trueup_settle(uuid, text, text, text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA billing FROM draqen_definer;
