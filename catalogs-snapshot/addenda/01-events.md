# Addendum 01: events added by `data-model/01-identity-access.md`

Same table format and legend as `catalogs/events.md` section 3.0 (columns: Event, Trigger · emitter, Payload extras · `updated_from`, Vis, WH, NT · RL, Other, Keys). All rows are emitted by module `identity`, visibility internal (`I`), store `AL` (audit row, `AU` in the transaction), no webhook unless stated, no rule trigger. 29 events (25 + 4 from interview patch P01, section I); every other event named in the identity file exists in the catalogue (v0.3 names were mapped: `workspace.deletion_requested`->`workspace.delete_requested`, `team.privacy_changed`->`team.visibility_changed`, `access_request.cancelled`->`access_request.canceled`, `role.restored`->`role.version_restored`, `elevation.started|ended`->`elevation.granted|reverted`, `member.activated`->`member.joined`, `member.reactivated`->`member.unsuspended`, `user.claimed`->`member.placeholder_claimed`, `auth.login_failed`->`auth.sign_in_failed`, `session.revoked`->`auth.session_revoked`, `auth_realm.enabled|disabled`->`auth_realm.updated`, `team_member.*`->`team.member_*`, `group_member.*`->`group.member_*`, `role_permission.changed`->folded into `role.published`).

## A. Workspace, user, member (extends 3.21 and 3.23)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `workspace.suspended` | billing/instance admin suspends the workspace (API then answers 403 `workspace_suspended`), or lifts it (`suspended=false`) | `reason enum(billing,abuse,admin,restored), suspended bool, by_instance_admin bool` · `{status}` | I | — | NT: system_notice (owners) | CI AU SIEM | V · W · AL |
| `member.updated` | admin edits title, `expires_at`, customer link or organisation of a membership (`member.update`) | `user_id uuid, changes [{key str, old, new}]` (keys: `title, expires_at, customer_id, organization_id`) · changed fields | I | Member/update | — | CI RT AU | V · W · AL |
| `member.expired` | expiry timer for a non-guest membership with `expires_at` (contractor) | `user_id uuid, expires_at ts` | I | Member/update | NT: system_notice (admins) | CI RT billing | T · W · AL |
| `member.merged` | placeholder/stub/duplicate merged into another user (`identity.reassign_user` mode `merge` finished) | `from_user_id uuid, to_user_id uuid, job_id uuid, counts {"<table>.<column>": int}` | I | Member/remove (source), Member/update (target) | NT: system_notice (admin who ran it) | CI RT AU | A · J · AL |
| `member.stub_created` | inbound email, portal or form from an unknown email creates a `users.status='stub'` row with a customer membership | `user_id uuid, email_hash str, customer_id uuid?, source enum(email,form,portal,slack,import), intake_source_id uuid?` | I | — | — | (not a seat) | A · W · AL |
| `user.disabled` | instance admin suspends or re-enables a user instance-wide (`users.status` `suspended`/`active`) | `user_id uuid, suspended bool, reason str?` | I (instance audit) | — | NT: system_notice (user) | CI SIEM AU | N · U · AL |

## B. Auth identity, credentials, domain rules (extends 3.21)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `auth_identity.linked` | first login with a new provider identity, or a user links a second identity | `user_id uuid, identity_id uuid, provider enum(firebase,oidc,local,magic_link), issuer_hash str` | I | — | NT: system_notice (user, when not the first identity) | SIEM AU | N · U · AL |
| `auth_identity.unlinked` | user or admin (`member.update`) unlinks an identity | `user_id uuid, identity_id uuid, provider str, by uuid` | I | — | NT: system_notice (user) | SIEM AU | N · U · AL |
| `auth.password_changed` | local credential change or password reset completed | `user_id uuid, method enum(change,reset), sessions_revoked bool` | I | — | NT: system_notice (user) | SIEM | N · U · AL |
| `domain_join_rule.created` | add a domain rule (internal in Security, customer from the customer page) | `rule {id, domain, member_type enum(internal,customer), customer_id?, role_id, mode enum(match_only,approval,auto_join), realm_id?, is_enabled bool}` | I | — | — | AU | V · W · AL |
| `domain_join_rule.updated` | edit mode, role, verification or enable flag | `rule …` · changed fields | I | — | — | AU | V · W · AL |
| `domain_join_rule.deleted` | remove a rule | `rule_id uuid, domain str` | I | — | — | AU | V · W · AL |

## C. Organizations (cross-company mode)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `organization.created` | instance admin creates a company record | `organization {id, slug, name}` | I (instance audit) | — | — | SIEM AU | V · N · AL |
| `organization.linked` | organisation attached to the workspace (`workspace_organizations`) | `organization_id uuid, slug str` | I | — | — | CI AU | A · W · AL |
| `organization.unlinked` | organisation detached (blocked while members or teams reference it) | `organization_id uuid` | I | — | — | CI AU | A · W · AL |

## D. Teams, app users, Applications (extends 3.7 and 3.21)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `team.deleted` | soft delete of a team with no issues (30 days before purge) | `team_id uuid, key str` | I | — | — | RT CI AU | V · W · AL |
| `app_user.updated` | app user renamed or activated/deactivated (`is_active`); inactive means all its keys and tokens fail with `app_user_disabled` | `app_user {id, name, is_active bool}` · changed fields | I | — | — | CI AU | V · W · AL |
| `oauth_app.suspended` | admin suspends an app (tokens refused, grants kept) or lifts the suspension | `app_id uuid, suspended bool, by uuid` | I | — | — | AU SIEM | V · W · AL |
| `oauth_app.secret_rotated` | client secret regenerated (old secret invalid at once) | `app_id uuid, rotated_by uuid` (secret never in payload) | I | — | — | AU SIEM | V · W · AL |

## E. Elevation (extends 3.21)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `elevation.requested` | eligible user asks for an elevation that needs approval (policy `requires_approval=true`) | `elevation {id, user_id, role_id, scope_type, scope_id?, reason str, requested_duration_s int}` | I | — | NT: access_request (approvers: holders of `elevation.grant`) | AU | V · W · AL |
| `elevation.denied` | approver denies | `elevation_id uuid, decided_by uuid, note str?` | I | — | NT: access_request (requester) | AU | V · W · AL |

## F. Issue shares (`issue_shares`, owned by 01 per R1)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `issue_share.created` | share dialog adds a guest user, customer user or customer organisation to an issue | `share {id, issue_id, identifier str, user_id?, customer_id?, level enum(view,comment,edit), expires_at?}` | I | — | NT: system_notice (grantee, email with link) | RT VZ AU IE (`share_added`) | V · I · IE |
| `issue_share.updated` | level or expiry changed | `share …` · `{level, expires_at}` | I | — | — | RT VZ AU IE | V · I · IE |
| `issue_share.revoked` | share removed, or revoked by member removal/expiry cascade | `share_id uuid, issue_id uuid, user_id?, customer_id?, cause enum(manual,member_removed,member_expired,issue_deleted)` | I | — | — | RT VZ AU IE (`share_removed`) | V · I · IE |
| `issue_share.expired` | expiry timer (`identity.expire_shares`; predicates never rely on it) | `share_id uuid, issue_id uuid` | I | — | — | RT VZ IE | T · I · IE |

## G. Payload schemas (JSON Schema 2020-12 fragments for the `payload` extras above)

```json
{
  "member.updated": {"type":"object","required":["user_id","changes"],"properties":{"user_id":{"type":"string","format":"uuid"},"changes":{"type":"array","items":{"type":"object","required":["key"],"properties":{"key":{"enum":["title","expires_at","customer_id","organization_id"]},"old":{},"new":{}}}}},"additionalProperties":false},
  "member.merged": {"type":"object","required":["from_user_id","to_user_id","job_id","counts"],"properties":{"from_user_id":{"type":"string","format":"uuid"},"to_user_id":{"type":"string","format":"uuid"},"job_id":{"type":"string","format":"uuid"},"counts":{"type":"object","additionalProperties":{"type":"integer","minimum":0}}},"additionalProperties":false},
  "member.stub_created": {"type":"object","required":["user_id","email_hash","source"],"properties":{"user_id":{"type":"string","format":"uuid"},"email_hash":{"type":"string"},"customer_id":{"type":["string","null"],"format":"uuid"},"source":{"enum":["email","form","portal","slack","import"]},"intake_source_id":{"type":["string","null"],"format":"uuid"}},"additionalProperties":false},
  "domain_join_rule.created": {"type":"object","required":["rule"],"properties":{"rule":{"type":"object","required":["id","domain","member_type","role_id","mode","is_enabled"],"properties":{"id":{"type":"string","format":"uuid"},"domain":{"type":"string"},"member_type":{"enum":["internal","customer"]},"customer_id":{"type":["string","null"],"format":"uuid"},"role_id":{"type":"string","format":"uuid"},"mode":{"enum":["match_only","approval","auto_join"]},"realm_id":{"type":["string","null"],"format":"uuid"},"is_enabled":{"type":"boolean"}}}},"additionalProperties":false},
  "issue_share.created": {"type":"object","required":["share"],"properties":{"share":{"type":"object","required":["id","issue_id","level"],"properties":{"id":{"type":"string","format":"uuid"},"issue_id":{"type":"string","format":"uuid"},"identifier":{"type":"string"},"user_id":{"type":["string","null"],"format":"uuid"},"customer_id":{"type":["string","null"],"format":"uuid"},"level":{"enum":["view","comment","edit"]},"expires_at":{"type":["string","null"],"format":"date-time"}}}},"additionalProperties":false},
  "issue_share.revoked": {"type":"object","required":["share_id","issue_id","cause"],"properties":{"share_id":{"type":"string","format":"uuid"},"issue_id":{"type":"string","format":"uuid"},"user_id":{"type":["string","null"],"format":"uuid"},"customer_id":{"type":["string","null"],"format":"uuid"},"cause":{"enum":["manual","member_removed","member_expired","issue_deleted"]}},"additionalProperties":false},
  "elevation.requested": {"type":"object","required":["elevation"],"properties":{"elevation":{"type":"object","required":["id","user_id","role_id","scope_type","reason"],"properties":{"id":{"type":"string","format":"uuid"},"user_id":{"type":"string","format":"uuid"},"role_id":{"type":"string","format":"uuid"},"scope_type":{"enum":["workspace","team","project","issue_type","customer","label"]},"scope_id":{"type":["string","null"],"format":"uuid"},"reason":{"type":"string"},"requested_duration_s":{"type":"integer","minimum":60}}}},"additionalProperties":false}
}
```
The remaining events of this addendum follow the table "Payload extras" column literally (flat objects with the listed keys, `additionalProperties:false`); machine-readable schemas are generated from the tables like for the catalogue.

## H. Consumers and mapping additions
- Webhook mapping (extends 4.1): `member.updated`, `member.expired` -> `Member/update`; `member.merged` -> `Member/remove` (source) and `Member/update` (target). No other event of this addendum has a webhook.
- Notification mapping (extends 4.2): `elevation.requested`, `elevation.denied` -> type `access_request`; the rest use `system_notice` as listed.
- Visibility filter: `issue_share.*` events carry `audience.shared_user_ids` / `audience.customer_ids` of the grantee so realtime invalidation reaches the grantee (catalogue 7.R13); the payload itself stays internal.
- Idempotency: key letters as in the Keys column (`V` = `type:entity_id:entity_version`, `T` timer, `A` association, `N` no version).
- `issue_share.*` also write `issue_events` rows (`share_added`, `share_removed`) through `02`'s history writer.

## I. Interview patch P01 (v0.5, Nov 17): SAML certificates and instance admins

Same legend. Emitter module `identity`, store `AL`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `auth_realm.certificate_rotated` | a SAML certificate changes state (`pending`->`active`, `active`->`retiring`, `retiring`->`retired`, new IdP certificate imported from metadata) by admin or job `identity.saml_cert_rotate` | `realm_id uuid, cert_id uuid, use enum(idp,sp_signing,sp_encryption), from_status str?, to_status enum(pending,active,retiring,retired), fingerprint_sha256 str, not_after ts, by uuid?` (never key material) | I | — | NT: system_notice (realm managers) | AU SIEM | V · W · AL |
| `auth_realm.certificate_expiring` | daily job `identity.saml_cert_expiry_check` finds a certificate expiring in 60, 30 or 7 days | `realm_id uuid, cert_id uuid, use str, not_after ts, days_left int` | I | — | NT: system_notice (realm managers) | SIEM | T · W · AL |
| `instance_admin.granted` | instance console or deploy bootstrap adds an instance admin (`workspace_id` null) | `user_id uuid, granted_by uuid?, mfa_required bool` | I (instance audit) | — | NT: system_notice (all instance admins) | SIEM AU | N · N · AL |
| `instance_admin.revoked` | instance admin removed or suspended instance-wide (last admin cannot be revoked) | `user_id uuid, revoked_by uuid` | I (instance audit) | — | NT: system_notice (all instance admins) | SIEM AU | N · N · AL |

Notes:
- `seat.changed` is **not registered here**: 06's addendum registers it (billing). 01 owns the trigger and the payload contract (`data-model/01-identity-access.md` 4.1.1: `user_id, member_type, delta_units, seats_before, seats_after, cause enum(joined,unsuspended,suspended,removed,expired,claimed,type_weight_changed,policy_changed)`; key `seat:<workspace_id>:<member_id>:<member.version>`).
- `security_level.*`, `issue.security_level_changed`, `security.override_used` belong to 02; `voucher.*`, `retention.cleanup_executed`, `billing.*` to 06. 01 only consumes them.
- Existing rows reused by P01 without change: `auth_realm.created|updated|deleted|tested` (`provider='saml'`), `auth.sign_in_succeeded|failed` (`method='saml'`), `member.joined` (`source='sso_jit'`), `member.suspended|unsuspended` (seat effects), `elevation.requested|granted|denied|reverted`.
- Instance-admin events have `workspace_id` null and are written to 06's `instance_audit_log`.
