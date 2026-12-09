# F10 events addendum (projects and roadmap)

Checked against `catalogs/events.md` and addenda 01 to 06 on Nov 17: the names below do not exist. Format and legend as in `events.md` 3.0 (columns Event | Trigger | Payload | Vis | WH | NT/RL | Other | Keys). Everything else F10 emits already exists: `project.*`, `project_update.*`, `milestone.created|updated|deleted`, `milestone.reached` (addendum 04), `project_label.*`, `project_template.*` (addendum 04), `project_role_default.updated` (addendum 03), `share_link.created|revoked|expired|accessed`, `favorite.*`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys (`IK · OS · Store`) |
|---|---|---|---|---|---|---|---|
| `project.template_applied` | project created from a template (`POST /v1/projects` with `template_id`) · `planning` | `project_id, template_id, milestone_count int, issue_count int, document_count int, reminder_rule_id uuid?` | I | - | - | RT AN | V · P · `planning_events` [project] (IK `project.template_applied:{project_id}`) |
| `project.health_suggested` | nightly auto-suggest job stores a suggestion without changing health (setting `projects.auto_health_suggest` on, a manual update exists within 14 d) · `planning` | `project_id, suggested enum(on_track,at_risk,off_track), current?, expected_pct num, actual_pct num` | I | - | - | RT | N · P · OB (IK `project.health_suggested:{project_id}:{yyyymmdd}`) |
| `roadmap.exported` | `POST /v1/roadmap/exports` succeeded (csv rows produced or png ticket issued) · `planning` | `format enum(csv,png), row_count int, filter_hash str` (no filter body) | I | - | - | AU | N · W · AL (IK `roadmap.exported:{request_id}`) |

Payload enum extensions: none.

Consumer notes: `project.template_applied` is consumed by `analytics` only. `project.health_suggested` is a UI hint: it is read through `projects.suggested_health` inside `scope_snapshot` of the next update and the project header chip; it writes no notification.

## Batch 27 additions (initiatives, project statuses, release pipelines; Nov 24 2026)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys (`IK · OS · Store`) |
|---|---|---|---|---|---|---|---|
| `initiative.created` | create in initiative list or detail · `planning` | `initiative {id, name, slug, status, owner_id?, target_date?}` | I | Initiative/create | NT: mention | RT AN | V · P · `planning_events` [initiative] |
| `initiative.updated` | edit fields or membership of projects · `planning` | `initiative {...}, changed[] (incl. project_ids)` · `{name, summary, owner_id, start_date, target_date}` | I | →Initiative/update | - | RT | V · P · `planning_events` [initiative] |
| `initiative.status_changed` | status picker · `planning` | `from, to enum(proposed,planned,active,completed,canceled)` (owner-approved Dec 3 2026, W1B7-P8; replaces the four-value set) | I | →Initiative/update | NT: initiative_update (owner, subscribers) | AN | V · P · `planning_events` [initiative] |
| `initiative.health_changed` | update post · `planning` | `from?, to enum(on_track,at_risk,off_track)` | I | →Initiative/update | NT: initiative_update | AN | V · P · `planning_events` [initiative] |
| `initiative.owner_changed` | owner picker · `planning` | `from_owner_id?, to_owner_id?` | I | →Initiative/update | NT: assignment (new owner) | AN | V · P · `planning_events` [initiative] |
| `initiative.archived` | archive · `planning` | `initiative_id` | I | →Initiative/update | - | RT | V · P · `planning_events` [initiative] |
| `initiative.unarchived` | unarchive · `planning` | `initiative_id` | I | →Initiative/update | - | RT | V · P · `planning_events` [initiative] |
| `initiative.deleted` | delete (projects detached) · `planning` | `initiative_id, detached_project_count int, converted_to_label_id?` (`converted_to_label_id` only when the delete used Convert to a label, F10 RULE-87, after first release) | I | Initiative/remove | - | RT AU | V · P · `planning_events` [initiative] |
| `initiative.restored` | undo delete · `planning` | `initiative {id, name, slug}` | I | →Initiative/update | - | RT | V · P · `planning_events` [initiative] |
| `initiative_update.created` | post update · `planning` | `update {id, initiative_id, author_id, health, body {text}, mention_user_ids}` | I | InitiativeUpdate/create | NT: initiative_update (owner, subscribers), mention | RT AN | V · P · `planning_events` [initiative] |
| `initiative_update.updated` | edit own update · `planning` | `update {...}` · `{body, health}` | I | →InitiativeUpdate/update | - | RT | V · P · `planning_events` [initiative] |
| `initiative_update.deleted` | delete update · `planning` | `update_id, initiative_id` | I | InitiativeUpdate/remove | - | RT | V · P · `planning_events` [initiative] |
| `project_status.created` | add project status in Settings > Projects > Statuses · `planning` | `status {id, name, category, color, is_default}` | I | - | - | AU | V · W · AL |
| `project_status.updated` | rename, recolour, reorder, set default · `planning` | `status {...}` · `{name, description, color, sort_key, is_default}` | I | - | - | AU | V · W · AL |
| `project_status.deleted` | delete or archive with replacement · `planning` | `status_id, replaced_by_status_id?, project_count int` | I | - | - | AU | V · W · AL |
| `release_pipeline.created` | create pipeline (later, F11-32) · `planning` | `pipeline {id, name, kind enum(continuous,scheduled), scope_type}` | I | - | - | AU | V · W · AL |
| `release_pipeline.updated` | edit stages or state · `planning` | `pipeline {...}` · `{name, stages, is_active}` | I | - | - | AU | V · W · AL |
| `release_pipeline.deleted` | delete pipeline · `planning` | `pipeline_id` | I | - | - | AU | V · W · AL |

Payload enum extension (existing event): `project.status_changed` now carries `from_status_id, to_status_id` and `from, to enum(backlog,planned,started,completed,canceled)` (the category; the six-value enum with `paused` is replaced). `project.created` snapshots carry `status_id`, `status_category`, `initiative_id?`.
