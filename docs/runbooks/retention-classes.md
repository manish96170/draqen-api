# Retention classes and the audit payload writer

Owner: platform (F00-U69). All retention numbers are provisional until counsel review (B50-9); counsel may only shorten them. Nothing here is a
compliance claim.

## What is pinned

`retention_targets` (migration `20260101000759_retention.sql`) is the instance registry of retainable classes. `internal/platform/audit/matrix_test.go`
and `matrix_data_test.go` hold the same table typed by hand from data-model 06 sections 14.1 and 24.4 and the batch 55 decisions. The dbtest
`TestRetentionMatrixEqualsTheSeed` compares both ways: every key, days, bounds, mechanism, tier (S, M, L), plan key and the "not important" flag.

- Exactly seven keys are workspace-configurable: `notifications_read`, `audit_log`, `deleted_items`, `email_raw`, `closed_issue_archive`,
  `identity.access_reviews`, `issue_events.detach`. Every other key is fixed (min = max).
- `audit_payloads` is fixed and follows `audit_log` (same partitions, same plan limit `audit.retention_days`). There is no `audit.payload_days` and no
  `webhook_payload_days`; the test fails if either key appears in `retention_targets`, `setting_defs` or `feature_registry`.
- A workspace cannot hold a `retention_policies` row for `audit_payloads` (foreign key on `(target, is_workspace_configurable)`).

## Adding or changing a class

1. Decide the value in the data-model docs (06 14.1 wins over 24.4) and record the owner decision.
2. Add the seed row in a new migration (never edit a merged one).
3. Add the entry to `classes` (full values) or `fixedOthers` (fixed, no tier M) in `matrix_data_test.go`. A seeded key without an entry fails the test;
   an entry without a seeded key fails it too.
4. A new configurable key needs an owner decision and a change of `configurable` in the same test.

## Audit payload writer

`audit.WritePayload` (`payload.go`) calls the thirteen-argument `audit.write` (migration `20260101000810`), the only way to `audit_payloads` for
`draqen_app`. Personal fields (`actor_label`, `target_label`, `ip`, `user_agent`, `before`, `after`) are stored in `audit_payloads` only; `audit_log`
keeps ids, enums and `payload_hash`, which covers `before` and `after` (`audit.canon_json`, RFC 8785 restricted to integers).

- Redaction (`redact.go`, `redact_keys.go`): a key is folded first (NFKC, an explicit locale-free case fold of ASCII, Latin-1, Cyrillic and Greek,
  separators and invisible characters removed) and redacted when it contains one of `secretKeyParts` or mixes ASCII with Greek or Cyrillic letters
  (homoglyphs). The list is English (password, passwd, pwd, passphrase, secret, token, apikey, authorization, bearer, cookie, privatekey, signingkey,
  configenc, credential) plus a conservative localised set for about 25 languages (ru, uk, el, es, pt, fr, it, de, nl, sv, da, no, fi, pl, cs, hu, tr, id, vi, ja,
  zh, ko, ar, he, th, hi). Matching is a substring match, so it over-redacts rather than misses; parts are at least 3 characters (2 for Han, kana and Hangul).
  The list is not exhaustive: a new language or word needs a new part in Go and in `audit.secret_key` (a new migration, because 810 cannot be edited after
  merge); a test parses both and fails on a difference. Token-shaped strings (bearer, JWT, vendor keys, PEM) are redacted under any key. The value becomes
  `"[redacted]"`. The function refuses a secret-like key with another value (a caller that skips the Go writer). Needs PostgreSQL 13+ (`normalize`) and a
  UTF8 database.
- Bounds: labels and user agent 256 characters; `before` and `after` 16 KB as jsonb prints them. A larger value keeps its keys: its longest strings are cut to
  what the excess requires (at least 64 bytes) and end in `…[truncated N bytes]`, and a root object gets `"_truncated": true`. Only a value without enough
  string content becomes `{"_truncated":true,"bytes":N,"keys":[...]}`. A value may nest 8 levels (`maxDepth`); a non-empty container on level 8 is replaced
  by `"[truncated]"`.
- Idempotency: `Entry.ID` (use `audit.IdempotencyID(ws, requestID, action, target)`) writes once per workspace; a replay with the same content answers
  `Inserted=false`, a replay with other content (any audit column or payload column, unless the payload was erased) is refused with SQLSTATE 23505. The id
  needs a READ COMMITTED transaction (0A000 otherwise): there is no unique key on `(workspace_id, id)` because the partitioned primary key is `(id, created_at)`.
- Erasure of personal fields is the `erasure.redact` job (U70), not a shorter age.
