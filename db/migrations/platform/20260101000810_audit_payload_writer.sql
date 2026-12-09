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
--  * a key that names a secret must hold the string "[redacted]" or the write is refused: the redaction of the Go writer is the primary control, this is the
--    second one for a caller that skips it. audit.secret_key is the one SQL test of a key and equals secretKeyParts of internal/platform/audit/redact_keys.go (a test
--    parses both): the key is NFKC-normalised (fullwidth letters fold to ASCII), case-folded by an explicit translate (ASCII, Latin-1, Cyrillic, Greek; no locale),
--    stripped of separators and invisible format characters, and matched by substring against the parts: English plus a conservative localised set (password,
--    passphrase, token, secret, api key, credential, private key, cookie in about 25 languages). The list is not exhaustive; a new part needs a new migration.
--    A key that mixes ASCII letters with Greek or Cyrillic letters (homoglyphs that NFKC keeps) counts as secret-like.
--    normalize() needs PostgreSQL 13+ and a UTF8 database; the harness and CI run postgres 16.
--  * nesting: before and after sit at level 1; a value may sit at level 8 at the deepest, so a container at level 8 must be empty (the Go constant maxDepth in canon.go).
--  * idempotency: p_id is the idempotency key of the audit row. A second call with the same id in the same workspace and the same content (action, level, outcome,
--    target, metadata and, unless erased, every payload column) writes nothing and answers r_inserted = false; the same id with other content is refused (23505).
--    Calls are serialised by an advisory lock on (workspace, id). The check needs READ COMMITTED (a fresh snapshot per statement): there is no unique key on
--    (workspace_id, id) because the partitioned primary key is (id, created_at), so under REPEATABLE READ or SERIALIZABLE a concurrent writer of the same id could
--    insert a duplicate. A call with p_id in such a transaction is refused (0A000); a call without p_id is not affected.
-- Privileges are set before the ownership change (the migration role may not GRANT on a function after it is owned by draqen_definer).
-- +goose Up
CREATE FUNCTION audit.utf16_key(p text) RETURNS int[] LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $f$
  SELECT coalesce(array_agg(CASE WHEN c.cp < 57344 THEN c.cp WHEN c.cp < 65536 THEN c.cp + 2097152 ELSE c.cp END ORDER BY c.o), '{}'::int[])
  FROM (SELECT ascii(ch) AS cp, o FROM regexp_split_to_table(p, '') WITH ORDINALITY AS s(ch, o)) c
$f$;

CREATE FUNCTION audit.secret_key(p text) RETURNS boolean LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $f$
  SELECT regexp_replace(translate(normalize(p, NFKC), 'ABCDEFGHIJKLMNOPQRSTUVWXYZÀÁÂÃÄÅÆÇÈÉÊËÌÍÎÏÐÑÒÓÔÕÖØÙÚÛÜÝÞİŞĞŁŚŹŻĆŃĄĘАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯЄІЇҐΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡΣΤΥΦΧΨΩΆΈΉΊΌΎΏς', 'abcdefghijklmnopqrstuvwxyzàáâãäåæçèéêëìíîïðñòóôõöøùúûüýþişğłśźżćńąęабвгдеёжзийклмнопрстуфхцчшщъыьэюяєіїґαβγδεζηθικλμνξοπρστυφχψωάέήίόύώσ'), '[-_. \u00AD\u200B-\u200F\u202A-\u202E\u2060-\u2064\uFEFF]', '', 'g')
      ~ '(password|passwd|pwd|passphrase|secret|token|apikey|authorization|bearer|cookie|privatekey|signingkey|configenc|credential|парол|токен|секрет|апиключ|приватныйключ|приватнийключ|ключдоступа|куки|таємниц|κωδικοσ|κωδικόσ|μυστικο|μυστικό|contraseña|contrasena|senha|segredo|credencial|motdepasse|mdp|jeton|segreto|passwort|kennwort|geheim|zugangsdaten|wachtwoord|lösenord|losenord|adgangskode|kodeord|passord|salasana|hasło|haslo|sekret|heslo|jelszó|jelszo|şifre|sifre|katasandi|rahasia|matkhau|mậtkhẩu|パスワード|パスコード|トークン|秘密|暗証|密码|密碼|口令|令牌|密钥|密鑰|비밀번호|암호|토큰|비밀|كلمةالمرور|كلمةالسر|رمز|سري|סיסמה|סיסמא|รหัสผ่าน|पासवर्ड|टोकन|गुप्त)'
    OR (normalize(p, NFKC) ~ '[A-Za-z]' AND normalize(p, NFKC) ~ '[\u0370-\u052F]')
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
  IF p_check AND EXISTS (SELECT 1 FROM jsonb_each(p) AS e(k, v) WHERE audit.secret_key(e.k) AND e.v IS DISTINCT FROM '"[redacted]"'::jsonb) THEN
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
  v_oldp record;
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
    IF current_setting('transaction_isolation') <> 'read committed' THEN
      RAISE EXCEPTION 'audit.write: an idempotency id needs a READ COMMITTED transaction (the duplicate check reads a fresh snapshot)' USING ERRCODE = '0A000';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('audit-write:' || v_ws::text || ':' || v_id::text, 0));
    SELECT l.created_at, l.action, l.level, l.outcome, l.target_type, l.target_id, l.metadata INTO v_old FROM public.audit_log l WHERE l.id = v_id AND l.workspace_id = v_ws;
    IF FOUND THEN
      SELECT x.actor_label, x.target_label, x.ip, x.user_agent, x.before, x.after, x.erased_at INTO v_oldp
        FROM public.audit_payloads x WHERE x.id = v_id AND x.workspace_id = v_ws AND x.created_at = v_old.created_at;
      IF v_old.action IS DISTINCT FROM p_action OR v_old.level IS DISTINCT FROM coalesce(p_level, 'log') OR v_old.outcome IS DISTINCT FROM coalesce(p_outcome, 'success')
         OR v_old.target_type IS DISTINCT FROM p_target_type OR v_old.target_id IS DISTINCT FROM p_target_id OR v_old.metadata IS DISTINCT FROM v_meta
         OR (v_oldp.erased_at IS NULL AND (v_oldp.actor_label IS DISTINCT FROM p_actor_label OR v_oldp.target_label IS DISTINCT FROM p_target_label OR v_oldp.ip IS DISTINCT FROM p_ip
           OR v_oldp.user_agent IS DISTINCT FROM p_user_agent OR v_oldp.before IS DISTINCT FROM p_before OR v_oldp.after IS DISTINCT FROM p_after)) THEN
        RAISE EXCEPTION 'audit.write: the idempotency id belongs to an audit row with other content' USING ERRCODE = '23505';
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

REVOKE ALL ON FUNCTION audit.utf16_key(text), audit.secret_key(text), audit.canon_json(jsonb, int, boolean), audit.payload_canonical(public.audit_payloads) FROM PUBLIC;
REVOKE ALL ON FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION audit.utf16_key(text), audit.secret_key(text), audit.canon_json(jsonb, int, boolean) TO draqen_definer;
GRANT EXECUTE ON FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) TO draqen_app;
GRANT CREATE ON SCHEMA audit TO draqen_definer;
ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA audit FROM draqen_definer;

SELECT ops.check_roles(true);
