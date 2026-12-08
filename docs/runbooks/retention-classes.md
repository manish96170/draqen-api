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

- Redaction (`redact.go`): keys that name a secret (password, token, api key, authorization, cookie, private key, `config_enc`, credential) and
  token-shaped strings (bearer, JWT, vendor keys, PEM) become `"[redacted]"`. The function refuses a secret-like key with another value.
- Bounds: labels and user agent 256 characters; `before` and `after` 16 KB as jsonb prints them. A larger value is stored as
  `{"_truncated":true,"bytes":N,"keys":[...]}`.
- Idempotency: `Entry.ID` (use `audit.IdempotencyID(ws, requestID, action, target)`) writes once per workspace; a retry answers `Inserted=false`.
- Erasure of personal fields is the `erasure.redact` job (U70), not a shorter age.
