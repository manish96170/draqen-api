# F21 permissions addendum (import, sync, export)

No new atoms and no new entitlement keys. F21 uses only existing catalogue rows: `import.create`, `import.read`, `import.rollback`, `import.bypass_gates`, `sync.connector.read`, `sync.connector.manage`, `sync.conflict.resolve`, `sync.unlink`, `export.view`, `export.workspace`, `export.compat`, `export.scheduled.manage`, `export.customer_data`, `export.download`, plus `security.level.assign|manage|override`, `issue.comment.internal.read`, `member.merge`, `gate.override` (owned elsewhere).
Entitlements used: `import`, `export`, `export_full`, `scheduled_reports`, `sync_connectors`, `security_levels`, limits `export.max_bytes`, `issues.max`, `storage.bytes`, `upload.max_bytes`, `teams.max`, `custom_fields.max`.
Clarification (no change to grants): `export.download` keeps condition `own_only`; holders of `export.workspace` can list others' exports but not download them (D-F21-9).

## D-F21-15 addendum (Nov 20): import bypass grants
`import.bypass_gates` stays but is only effective under an active import bypass grant (F21 section 17). One new atom issues grants.
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `import.bypass_grant.manage` | Issue and revoke time-limited import bypass grants (explicit expiry, team scope, reason) | workspace | - | internal | `import` | security | POST/DELETE /v1/import-bypass-grants; Admin > Import > Bypass grants |

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `import.bypass_grant.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
