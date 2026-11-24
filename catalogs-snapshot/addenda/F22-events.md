# F22 events addendum (audit, retention, security levels)

Checked against `catalogs/events.md` and addenda 01 to 06 on Nov 17: the name below does not exist. Format and legend as in `events.md` 3.0.

| Event | Trigger | Payload | Order | Webhook | Notify / Rule | Consumers | Idempotency key / store |
|---|---|---|---|---|---|---|---|
| `security_level.preview_viewed` | admin or level owner opens "who can see this level" (`GET /v1/security-levels/{id}/preview`); `issues` | `level_id uuid, viewer_id uuid, page int, expanded_user_count int` | I | - | - | AU (level `log`) | N · W · AL (IK `security_level.preview_viewed:{viewer_id}:{level_id}:{5-min bucket}`) |

Everything else F22 emits already exists: `audit.exported`, `audit.verified`, `audit_anchor.written|failed`, `audit_sink.*`, `retention_policy.updated`, `retention.purge_completed`, `retention.cleanup_executed`, `retention.importance_changed`, `security_level.*`, `security_default.*`, `issue.security_level_changed`, `security.override_used`, `security.access_denied_probe`, `webhook.restricted_access_changed`.
