# Addendum F19: events added by `features/F19-webhooks-api-keys-oauth.md`

Same table format and legend as `catalogs/events.md` section 3.0. Emitter module `webhooks` (W) or `identity` (I-mod). Visibility internal, no webhook unless stated. No new permission atoms are needed (see `F19-permissions.md`).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `api_key.updated` | rename or change of team restriction of a key (scopes and expiry are immutable: rotate instead) | `key_id uuid, changes [{key str, old, new}]` (keys `name`, `team_ids`) | I | — | — | AU | V · W · AL |
| `oauth_app.approval_requested` | an app created by a non-approver lands in `pending_approval` | `app_id uuid, requested_by uuid, scopes str[]` | I | — | NT: system_notice (holders of `oauth_app.approve`) | AU | V · W · AL |
| `oauth_grant.reuse_detected` | a rotated refresh token was presented again; the whole grant is revoked | `grant_id uuid, app_id uuid, user_id uuid, token_id uuid` | I | — | NT: system_notice (grantor, admins) | AU SIEM | `oauth_reuse:{grant_id}:{token_id}` · E · AL |
| `webhook.url_changed` | `url` or `custom_headers` edited on a hook (always audited, mandatory when `include_internal` or `include_restricted` is on) | `webhook_id uuid, old_host str, new_host str, internal bool, restricted bool` | I | — | — | AU | V · W · AL |

## Reference closure for webhook types (R2-S2, batch 18)

No new event names. Rule: `eventproj` computes the issue ids that each event body embeds or references and writes the strictest level into `ctx.security_level_id` (`ctx.refs_security_level_ids[]` when several); webhook fan-out then suppresses the event unless the hook has `include_restricted` (F19 RULE-13). A type is deliverable only while its row of the 22-type matrix test passes. The column below extends `events.md` 4.1 (frozen base file) and is the binding source for the matrix.

| Webhook resource type | References an issue (levels) | Populates `ctx` |
|---|---|---|
| `Issue`, `Comment`, `Attachment`, `Worklog`, `Reaction`, `IssueRelation` | always (the issue itself, or both issues of a relation: strictest level) | F04, F05 |
| `IssueSLA` | yes, the issue | F15 |
| `CustomerRequest` | yes, linked issues | F14 |
| `RuleRun` | yes when the run names issues in `trigger` or `actions` | F18 |
| `Cycle`, `Project`, `ProjectUpdate`, `Milestone` | yes when the body embeds issue lists, counts or titles (rollup bodies); strictest level of the embedded issues | F10, F11 |
| `Document` | only when the body embeds issue references | F12 |
| `IssueLabel` | no | none |
| `User`, `Member`, `Release`, `Component`, `KbArticle`, `Customer`, `OAuthApp` | no (pass the matrix trivially) | none |
