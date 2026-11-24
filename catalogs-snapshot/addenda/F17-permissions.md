# Addendum F17: permission atoms for notifications and realtime

**No new atoms.** `features/F17-notifications-realtime.md` uses only existing atoms:

| Operation | Atom |
|---|---|
| Own inbox, prefs, push devices (`/v1/notifications*`, `/v1/me/notification-prefs`, `/v1/me/push-subscriptions*`) | `me.notifications.manage` (baseline) |
| Reminders (`/v1/issues/{id}/reminder`, `/v1/me/reminders`) | `me.favorites.manage` (baseline) plus `issue.read` |
| Admin override of a user's prefs | `notification.override.user` |
| Workspace/team defaults | `notification.defaults.manage` |
| Mandatory locks | `notification.lock.manage` |
| SSE `/v1/events`, poll | `workspace.read`; channel `sys` also `me.permissions.read` |
| `/v1/sync`, `/v1/sync/bootstrap` | `me.drafts.manage` (baseline) plus each provider's own read atom |
| Presence | `servicedesk.presence` plus `issue.read` |
| Bulk marking importance of others' items | `retention.cleanup` (addendum 06) |
| Unlock the browser store key (`POST /v1/sync/storage-key`, strict data rules, Nov 20) | `me.drafts.manage` (baseline, same as the sync endpoints) |
| Remove own browser key (`DELETE /v1/sync/storage-key/{device_id}`) | `me.sessions.manage` (baseline) |
| Read the strict data rules page and aggregates | `security_policy.read` |
| Enable or disable strict data rules, rotate device keys (`PUT /v1/workspace/strict-data-rules`, `POST .../rotate-keys`) | `security_policy.manage` (Owner and Admin; audit `security`; no new atom, a separate atom was considered and rejected to keep the 438 and because the same role already owns the other workspace security switches) |

Plan entitlements: Slack/Teams cells need `chat_integrations`; no other gate.

## F17.P Plan key registered (Nov 20, strict data rules, D-BDB-8)
| Key | Min plan | Source or note |
|---|---|---|
| `strict_data_rules` | Enterprise | owner decision Nov 20 (batch 14): Enterprise includes it; Free, Pro and Plus can get it as the add-on `strict_data_rules` (same mechanism as `docs_collab`, `data-model/06` 13.5a); `lock_mode` `write_block` except that switching the policy off is always allowed |

