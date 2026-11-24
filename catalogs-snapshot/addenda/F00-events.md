# Addendum F00: events added by `features/F00-platform-kit.md`

Same table format and rules as `catalogs/addenda/06-events.md` (internal visibility, no webhook, instance events have `workspace_id` null and `sync_id` null, never carry secrets).

## F00.1 New events (3), emitter `platform` (migration runner and health prober)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `system.migration_applied` | `dq migrate up` / boot migrator finished one migration; `platform/migrate` | `module str, version str, name str, phase enum(expand,contract), duration_ms int, release str`; `workspace_id` null | I | — | — | OB | N · N · OB (IK `system.migration_applied:{module}:{version}`) |
| `system.migration_failed` | a migration errored and was rolled back (or left a `dirty` marker for `-- +notx` files); `platform/migrate` | `module str, version str, phase enum(expand,contract), error str (<= 1 KB, no SQL parameters), dirty bool`; `workspace_id` null | I | — | NT: system_notice (instance admins) | alarm | N · N · OB (IK `system.migration_failed:{module}:{version}:{attempt}`) |
| `system.config_reloaded` | `observability.level` or other hot-reloadable `instance_config` key changed value in a running instance (one event per key per change, emitted by the instance that detects it first via advisory-lock claim); `platform/config` | `key str, old json, new json` (non-secret keys only); `workspace_id` null | I | — | — | OB | T · N · OB (IK `system.config_reloaded:{key}:{version}`) |

## F00.2 Changes to existing catalogue rows
| Event | Change |
|---|---|
| `system.dlq_message_received` | payload gains optional `adapter enum(sqs,postgres)`; no other change |
| `system.health_changed` | `component` enum gains `migrations` and `outbox` |
