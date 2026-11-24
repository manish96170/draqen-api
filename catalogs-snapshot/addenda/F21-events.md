# F21 events addendum (import, sync, export)

Checked against `catalogs/events.md` and addenda 01 to 06 and F22 on Nov 17: the name below does not exist. Format and legend as in `events.md` 3.0.

| Event | Trigger | Payload | Order | Webhook | Notify / Rule | Consumers | Idempotency key / store |
|---|---|---|---|---|---|---|---|
| `sync_connector.reauth_required` | an `auth` error (401/403, revoked token, expired OAuth refresh) stops a connector; `Syncer` sets `status='error'` and integration `needs_reauth`; at most once per 6 h per connector; `syncer` | `connector_id uuid, system enum(linear,jira), integration_id uuid, error_code str, first_failed_at ts` | I | - | NT: system_notice (connector owner and workspace admins) | AU | T · W · `sync_log` (IK `sync_connector.reauth_required:{connector_id}:{6-hour bucket}`) |

Everything else F21 emits already exists: `import_job.*`, `import_mapping_preset.saved|deleted`, `gate.bypassed`, `member.placeholder_created|claimed`, `sync_connector.*`, `sync_event.received`, `sync_item.synced|unlinked`, `sync_conflict.detected|resolved`, `sync_error.queued|retried|skipped`, `export_job.*`, `export_schedule.*`, `export_recipient.*`, `security.override_used`.

## D-F21-15 addendum (Nov 20): import bypass grants
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `import_bypass_grant.issued` | admin or superadmin issued a grant · `importer` | `grant_id uuid, grantee_user_id uuid, team_ids uuid[], expires_at ts, reason str, issued_by uuid` | I | - | NT: system_notice (grantee, workspace owners) | AU SIEM | V · W · AL |
| `import_bypass_grant.revoked` | grant revoked before expiry · `importer` | `grant_id uuid, revoked_by uuid` | I | - | NT: system_notice (grantee) | AU SIEM | V · W · AL |
| `import_bypass_grant.expired` | grant reached `expires_at` (tick) or ended a running job · `importer` | `grant_id uuid, job_id uuid?` | I | - | NT: system_notice (grantee, 24 h warning as `.expiring` text) | AU SIEM | `import_bypass_grant.expired:{grant_id}` · T · AL |
| `gate.bypass_recorded` | engine skipped a gate for a chunk under a grant · `importer` | `job_id uuid, grant_id uuid, gate_id uuid, team_id uuid, issue_count int` | I | - | - | AU SIEM | `gate.bypass_recorded:{job_id}:{gate_id}:{chunk}` · W · AL |
