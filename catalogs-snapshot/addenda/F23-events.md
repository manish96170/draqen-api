# Addendum F23 (dashboards, analytics, BI): events missing from `catalogs/events.md` and `addenda/04-events.md`

Source: `features/F23-dashboards-analytics.md`. Format = `addenda/04-events.md` (Event | Trigger · emitter | Payload extras | Vis | WH | NT · RL | Other | Keys `IK · OS · Store`). Permission atoms: **none added** (F23 uses only existing atoms; verified against `catalogs/permissions.md` 2.9 and `addenda/04-permissions.md`).

## A. New events

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `dashboard.restored` | undo of a dashboard delete within the 30-day trash (`dashboards`) | `dashboard {id, name, scope, owner_id, layout json, version}`, `links_revoked int`, `schedules_disabled int` | I | — | — | RT | V · E · `planning_events` [dashboard] |
| `report_run.skipped` | scheduled run not executed: run-as user inactive or lost access, entitlement `scheduled_reports` lapsed, dashboard deleted, no recipients left (`jobs-reports`) | `schedule_id, run_id, dashboard_id, reason enum(run_as_lacks_access,entitlement,dashboard_deleted,no_recipients)` | I | — | NT: system_notice (schedule creator) | — | T · E · `report_runs` |
| `bi_credential.created` | admin creates a BI login role (`reporting`) | `credential {id, label, role_name, expires_at, allowed_cidr_count int, include_restricted bool}` (no password) | I | — | — | AU SIEM | V · E · `audit_log` |
| `bi_credential.rotated` | password rotated | `credential_id, role_name` | I | — | — | AU SIEM | V · E · `audit_log` |
| `bi_credential.revoked` | revoked by admin, or workspace lost `bi_access`, or credential expired | `credential_id, role_name, reason enum(admin,expired,entitlement), sessions_terminated int` | I | — | NT: system_notice (credential creator) | AU SIEM | V · E · `audit_log` |
| `analytics.rebuild_requested` | admin or import completion requests a rollup rebuild (`rollups`) | `job_id, rollups str[], from date, to date, trigger enum(admin,import,migration), import_job_id?` | I | — | — | AU | V · J · `audit_log` |

`bi_credential.expired` is not a separate event: expiry is emitted as `bi_credential.revoked` with `reason='expired'` by `tick-expiry`.

## B. Enum extensions to catalogue events (no new names)

| Event (catalogue section) | Extension | Reason |
|---|---|---|
| `job.started` `kind` (3.23, see `addenda/06-events.md`) | add `analytics_rebuild` | long-running rollup rebuild is user-visible in the job channel |
| `share_link.created` `link.resource_type` (3.12) | `tv` is expressed as `resource_type='dashboard'` with `purpose='tv'` (no separate resource type); payload gains `purpose enum(share,tv)` | `share_links.purpose` of 04 8.1 |
| `dashboard.updated` (3.12) | `changed` may contain `layout`; layout-only saves are debounced to one event per 60 s per dashboard and actor | grid editor saves frequently |
| `dashboard_schedule.created` `schedule.channel` (3.12) | channel is `multi` when recipients span email and chat routes; recipients detail stays in the table | `dashboard_schedules.recipients` is multi-channel |

## C. Consumers

`events-analytics` consumes the events listed in F23 section 5 as dirty markers (never as values). `jobs-reports` emits `report_run.*`. `security_level.member_added|member_removed|archived` and `issue.security_level_changed` purge `analytics_cache` for the workspace (consumer `events-analytics`, UNLOGGED table).
