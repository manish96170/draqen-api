# Addendum F20: events added by `features/F20-integrations-git-slack-teams.md`

Same table format as `catalogs/events.md` section 3.19 (domain `integrations`). Everything else F20 emits or consumes already exists in the catalogue (`integration.*`, `git_repo.*`, `git_link.*`, `git_branch.created`, `git_commit.pushed`, `git_pr.*`, `chat_*`, `external_account.*`, `channel_route.*`).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `git_repo.hook_status_changed` | daily `git.verify_hooks`, manual verify, or a rejected signature burst changes `git_repo_links.hook_status` | `repo_id, integration_id, from enum(ok,missing,invalid_signature,unknown), to enum(...)` | I | none | NT: system_notice (admins, only when `to` is `missing` or `invalid_signature`) | RT | V · W · AL |
| `integration.secret_expiring` | `integrations.expiry_warn` (daily) finds `secret_expires_at` within 14 / 7 / 1 days and no refresh token | `integration_id, expires_at ts, days_left int` | I | none | NT: system_notice (admins) | AN | `{integration_id}:{days_left}` · N · AL |
| `chat_interaction.received` | verified Slack/Teams interactive payload (button, select, modal submit) | `provider, kind enum(block_action,view_submission,adaptive_action), action_id str, user_ref {external_id, user_id?}, issue_id?, channel_id` | I | none | none | AN | X · N · `integration_event_log` |
| `chat_message.suppressed` | a route or thread sync post was blocked by a safety rule | `provider, channel_id, rule_id?, issue_id, reason enum(security_level,audience_external_internal_data,audience_mismatch,visibility_internal,rate_limited,channel_missing)` | I | none | none | AN | `chat:{rule_id}:{issue_id}:{reason}` · I · `integration_event_log` |
| `chat_link.unfurled` | `link_shared` / Teams `queryLink` answered | `provider, channel_id, issue_ids uuid[], shown enum(full,minimal,none)` | I | none | none | AN | X · N · `integration_event_log` |

Notes: `Vis` I = internal only, none in WH column = no outgoing webhook resource. `chat_message.suppressed` is aggregated per `(rule, reason)` per minute in the store (counter in payload `count`) so a noisy route cannot flood `integration_event_log`.
