# Addendum F09 (triage, my issues, home, navigation): catalogue additions

Source: `features/F09-triage-my-issues-home.md` section 5 (R12). No new event types are needed: F09 emits only catalogue events. The items below are catalogue **extensions**.

## 1. Payload and enum extensions
| Event | Extension | Reason |
|---|---|---|
| `user_prefs.updated` | `keys` enum adds `home_layout`, `my_issues_state`, `default_home` | new `user_prefs` columns (03 requests) |
| `issue.status_changed` | `via` already lists `triage`; F09 always sets it | filter/analytics |
| `issue.assignee_added` | `source` value `triage` (round-robin responsible assignment) | catalogue lists `triag...`; spelled `triage` here |
| `issue.triage_declined` | `reason_code` = `resolutions.key` of kind `decline_reason`; `comment_id` present only when the requester was notified | clarification |

## 2. Rule trigger (catalogue 4.3 trigger table, row to add)
| Trigger id | Event | Filters | Notes |
|---|---|---|---|
| `issue_triage_entered` | `issue.triage_entered` | team, `channel`, issue type, `intake_source_id`, customer, component, title/description text | after-commit (R11); entitlement `triage_rules` (Plus); issue must still be `triage_state='pending'` at action time |

Rule action to add to the registry (06 3.1.1 action list): `triage.accept` (params in F09 5.4; actor type `rule`; gates apply).

## 3. Settings keys (for 03's registry, listed here for traceability)
`triage.responsible_user_ids`, `triage.responsible_mode`, `triage.restrict_to_responsible`, `triage.accept_status_id`, `triage.decline_requires_text`, `triage.notify_requester_default`, `triage.show_decline_reason`, `triage.snooze_max_days`, `home.layout`, `home.default_target`; all changes emit the catalogue event `setting.updated`.

## 4. Job and retention registry contributions (06)
| Kind / key | Cadence / value | Note |
|---|---|---|
| job `me.prune_recents` | daily | deletes `recent_items` beyond 100 per user or older than 90 days |
| retention `me.recent_items` | 90 d / 100 rows | mirrors 04 10.2 |
