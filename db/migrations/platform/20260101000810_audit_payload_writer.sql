-- +module: platform
-- +phase: expand
-- Owner: F00 (U69). The write path of the personal part of an audit row (data-model 06 12.2a, DEC-3). audit.write (merged, six arguments) inserts an EMPTY payload
-- row; this adds an overload that also stores actor_label, target_label, ip, user_agent, before and after, in the same transaction as the audit row:
--  * draqen_app still has no INSERT on audit_payloads: the new overload is SECURITY DEFINER, owned by draqen_definer, workspace from the GUC (never an argument),
--    EXECUTE for draqen_app only, like the six-argument function. It is an overload, not a new name, so lockorderlint still classes every call as audit.write.
--  * the hash of the row stays inside the database: audit.canon_json (new, immutable) is the RFC 8785 form of a jsonb value restricted to objects, arrays, strings,
--    booleans, null and integers (the form internal/platform/audit/canon.go builds), and audit.payload_canonical now includes before and after, so
--    payload_hash covers them and the Go verifier recomputes it. A value without a canonical form (a fraction, an integer beyond 2^53, more than 8 levels) is refused.
--  * bounds: labels 256 characters, user_agent 256 (the CHECK), before and after 16 KB each as stored text. Refused, not truncated: the Go writer truncates first.
--  * a key that names a secret (password, secret, token, api key, authorization, cookie, private key, config_enc, credential) must hold the string "[redacted]"
--    or the write is refused: the redaction of the Go writer is the primary control, this is the second one for a caller that skips it.
--  * idempotency: p_id is the idempotency key of the audit row. A second call with the same id in the same workspace writes nothing and answers r_inserted = false;
--    the same id with another action or target is refused (23505). Calls are serialised by an advisory lock on (workspace, id).
-- Privileges are set before the ownership change (the migration role may not GRANT on a function after it is owned by draqen_definer).
-- +goose Up
CREATE FUNCTION audit.utf16_key(p text) RETURNS int[] LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $f$
  SELECT coalesce(array_agg(CASE WHEN c.cp < 57344 THEN c.cp WHEN c.cp < 65536 THEN c.cp + 2097152 ELSE c.cp END ORDER BY c.o), '{}'::int[])
  FROM (SELECT ascii(ch) AS cp, o FROM regexp_split_to_table(p, '') WITH ORDINALITY AS s(ch, o)) c
$f$;

CREATE FUNCTION audit.canon_json(p jsonb, p_depth int DEFAULT 0, p_check boolean DEFAULT false) RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog AS $f$
DECLARE
  t text := jsonb_typeof(p);
  n numeric;
  r text;
BEGIN
  IF p_depth > 8 THEN
    RAISE EXCEPTION 'audit.canon_json: nesting deeper than 8 levels' USING ERRCODE = '22023';
  END IF;
  IF p IS NULL OR t = 'null' THEN
    RETURN 'null';
  ELSIF t = 'boolean' THEN
    RETURN p #>> '{}';
  ELSIF t = 'string' THEN
    RETURN to_jsonb(p #>> '{}')::text;
  ELSIF t = 'number' THEN
    n := (p #>> '{}')::numeric;
    IF n <> trunc(n) OR abs(n) > 9007199254740992 THEN
      RAISE EXCEPTION 'audit.canon_json: a number has no canonical form here (fraction or beyond 2^53)' USING ERRCODE = '22023';
    END IF;
    RETURN trunc(n)::bigint::text;
  ELSIF t = 'array' THEN
    SELECT '[' || coalesce(string_agg(audit.canon_json(e.v, p_depth + 1, p_check), ',' ORDER BY e.o), '') || ']' INTO r FROM jsonb_array_elements(p) WITH ORDINALITY AS e(v, o);
    RETURN r;
  END IF;
  IF p_check AND EXISTS (SELECT 1 FROM jsonb_each(p) AS e(k, v) WHERE e.k ~* '(pass(word|wd)|secret|token|api[_-]?key|authorization|cookie|private[_-]?key|config_enc|credential)' AND e.v IS DISTINCT FROM '"[redacted]"'::jsonb) THEN
    RAISE EXCEPTION 'audit.canon_json: a secret-like key holds a value that is not "[redacted]"' USING ERRCODE = '22023';
  END IF;
  SELECT '{' || coalesce(string_agg(to_jsonb(e.k)::text || ':' || audit.canon_json(e.v, p_depth + 1, p_check), ',' ORDER BY audit.utf16_key(e.k)), '') || '}' INTO r FROM jsonb_each(p) AS e(k, v);
  RETURN r;
END
$f$;

CREATE OR REPLACE FUNCTION audit.payload_canonical(r public.audit_payloads) RETURNS text LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog AS $f$
BEGIN
  RETURN '{"actor_label":' || coalesce(to_jsonb(r.actor_label)::text, 'null')
    || ',"after":' || audit.canon_json(r.after, 1) || ',"before":' || audit.canon_json(r.before, 1)
    || ',"created_at":' || to_jsonb(to_char(r.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'))::text
    || ',"erased_at":' || coalesce(to_jsonb(to_char(r.erased_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'))::text, 'null')
    || ',"id":' || to_jsonb(r.id::text)::text
    || ',"ip":' || coalesce(to_jsonb(host(r.ip))::text, 'null')
    || ',"target_label":' || coalesce(to_jsonb(r.target_label)::text, 'null')
    || ',"user_agent":' || coalesce(to_jsonb(r.user_agent)::text, 'null')
    || ',"workspace_id":' || to_jsonb(r.workspace_id::text)::text || '}';
END
$f$;

CREATE FUNCTION audit.write(p_action text, p_level text, p_outcome text, p_target_type text, p_target_id uuid, p_meta jsonb,
  p_id uuid, p_actor_label text, p_target_label text, p_ip inet, p_user_agent text, p_before jsonb, p_after jsonb)
RETURNS TABLE (r_id uuid, r_inserted boolean)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, audit AS $f$
DECLARE
  v_id uuid := coalesce(p_id, gen_random_uuid());
  v_now timestamptz := now();
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_meta jsonb := audit.check_metadata(p_meta);
  v_pay public.audit_payloads;
  v_old record;
BEGIN
  IF v_ws IS NULL THEN
    RAISE EXCEPTION 'audit.write: no workspace in the transaction' USING ERRCODE = '42501';
  END IF;
  IF char_length(p_actor_label) > 256 OR char_length(p_target_label) > 256 OR char_length(p_user_agent) > 256
     OR octet_length(p_before::text) > 16384 OR octet_length(p_after::text) > 16384 THEN
    RAISE EXCEPTION 'audit.write: a payload field is over its bound (labels and user agent 256 characters, before and after 16 KB)' USING ERRCODE = '54000';
  END IF;
  PERFORM audit.canon_json(p_before, 1, true), audit.canon_json(p_after, 1, true);
  IF p_id IS NOT NULL THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('audit-write:' || v_ws::text || ':' || v_id::text, 0));
    SELECT l.action, l.target_type, l.target_id INTO v_old FROM public.audit_log l WHERE l.id = v_id AND l.workspace_id = v_ws;
    IF FOUND THEN
      IF v_old.action IS DISTINCT FROM p_action OR v_old.target_type IS DISTINCT FROM p_target_type OR v_old.target_id IS DISTINCT FROM p_target_id THEN
        RAISE EXCEPTION 'audit.write: the idempotency id belongs to another audit row' USING ERRCODE = '23505';
      END IF;
      r_id := v_id; r_inserted := false;
      RETURN NEXT; RETURN;
    END IF;
  END IF;
  INSERT INTO public.audit_payloads (id, created_at, workspace_id, actor_label, target_label, ip, user_agent, before, after)
  VALUES (v_id, v_now, v_ws, p_actor_label, p_target_label, p_ip, p_user_agent, p_before, p_after) RETURNING * INTO v_pay;
  INSERT INTO public.audit_log (id, created_at, workspace_id, payload_hash, actor_type, actor_id, action, level, category, target_type, target_id, outcome, metadata)
  VALUES (v_id, v_now, v_ws, sha256(convert_to(audit.payload_canonical(v_pay), 'UTF8')),
    coalesce(nullif(current_setting('app.actor_type', true), ''), 'anonymous'), nullif(current_setting('app.user_id', true), '')::uuid,
    p_action, coalesce(p_level, 'log'), coalesce(v_meta ->> 'category', CASE WHEN p_level = 'security' THEN 'security' ELSE 'config' END),
    p_target_type, p_target_id, coalesce(p_outcome, 'success'), v_meta);
  r_id := v_id; r_inserted := true;
  RETURN NEXT;
END
$f$;

REVOKE ALL ON FUNCTION audit.utf16_key(text), audit.canon_json(jsonb, int, boolean), audit.payload_canonical(public.audit_payloads) FROM PUBLIC;
REVOKE ALL ON FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION audit.utf16_key(text), audit.canon_json(jsonb, int, boolean) TO draqen_definer;
GRANT EXECUTE ON FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) TO draqen_app;
GRANT CREATE ON SCHEMA audit TO draqen_definer;
ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA audit FROM draqen_definer;

SELECT ops.check_roles(true);
