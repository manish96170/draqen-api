# Addendum F01: events added by `features/F01-auth-realms-sessions.md`

Same table format and legend as `catalogs/events.md` section 3.0. Module `identity` (auth), visibility internal (`I`), store `AL`, no webhook, no rule trigger. Six events; every other event used by F01 exists in the catalogue or in `addenda/01-events.md`. Also: `auth.two_factor_changed` gains the payload delta `method enum(totp,recovery)`; `auth.sign_in_succeeded.method` enum gains `password, magic_link, oidc, saml, firebase_embedded, instance, break_glass`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `auth.account_locked` | local credential reaches 5 consecutive failures (once per lock period) | `user_id uuid, realm_id uuid, locked_until ts, ip_hash str` | I | — | NT: system_notice (user) | SIEM | N · U · AL |
| `auth.refresh_reuse_detected` | a rotated refresh token is presented again outside the 10 s grace; family and session revoked | `user_id uuid, session_id uuid, realm_id uuid, ip_hash str` | I | — | NT: system_notice (user, admins with `session.revoke.any`) | SIEM | N · U · AL |
| `auth.break_glass_used` | instance break-glass CLI link redeemed (instance level, `workspace_id` null) | `user_id uuid, ip_hash str, reason str` | I (instance audit) | — | NT: system_notice (all instance admins) | SIEM AU | N · U · AL |
| `auth.signing_key_rotated` | job `auth.rotate_signing_keys` promotes or retires a Draqen signing key (instance level) | `kid str, status enum(pending,active,retiring,retired)` | I (instance audit) | — | NT: system_notice (instance admins) | SIEM | N · W · AL |
| `auth.password_reset_requested` | forgot-password request for an existing local credential (not emitted for unknown emails) | `user_id uuid, realm_id uuid, ip_hash str` | I | — | — | SIEM | N · U · AL |
| `member.join_requested` | login created a `pending` membership through a `domain_join_rules` rule with `mode='approval'` | `user_id uuid, member_id uuid, member_type enum(internal,customer), rule_id uuid, customer_id uuid?` | I | — | NT: system_notice (admins, Support lead, customer admin of the org) | AU | V · W · AL |
