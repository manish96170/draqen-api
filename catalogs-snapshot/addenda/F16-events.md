# Addendum F16 (support desk and email channel): events

Source: `features/F16-support-desk-email.md`. Table format, legends and snapshot types are those of `catalogs/events.md` section 3.0: **Event** | **Trigger · emitter** | **Payload extras · `updated_from`** | **Vis** | **WH** | **NT · RL** | **Other** | **Keys** (`IK · OS · Store`). Emitter module: `desk`.

Totals: **6 new events**, **2 payload amendments**.

## A. New events

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `queue_config.updated` | team queue settings changed (`PUT /v1/tickets/queue/config`: default view, auto-assign strategy, collision window) | `team_id, changed str[]` · `updated_from` | I | - | - | AU | V · W · AL |
| `queue.round_robin_assigned` | auto-assign consumer picked an agent for a new ticket | `issue_id, team_id, user_id, strategy enum(round_robin)` | I | - | - | AN | N · I · IE |
| `csat_config.updated` | CSAT enabled/disabled or delay/template/min-interval/alert settings changed for workspace or team | `scope enum(workspace,team), team_id?, changed str[]` · `updated_from` | I | - | - | AU | V · W · AL |
| `email_template.created` | first override of a template for (event_key, language, team) | `template {id, event_key, language, team_id?, version}` | I | - | - | AU | V · W · AL |
| `email_template.reset` | override deleted, fallback to default | `event_key, language, team_id?` | I | - | - | AU | V · W · AL |
| `email_message.unsubscribed` | recipient used the unsubscribe link of a notification/CSAT mail | `address, scope enum(ticket,workspace), issue_id?` | I | - | - | AN AU | N · N · `email_suppressions` |

## B. Payload amendments to existing rows

| Event | Amendment |
|---|---|
| `comment.created` | `source` enum already lists `email`, `macro`, `canned`; F16 adds optional `original_lang str?` and `translated bool` when the agent used translate-my-reply (the comment body is the translated text, the agent's original is kept in `comments.original_body_json`, request F16-R2 to 02). |
| `email_template.updated` | payload `template {key, language, version}` gains `team_id?` and `event_key` (same value as `key`) because F16 stores overrides per team. |
