# Addendum 04 (planning, views, content): events missing from `catalogs/events.md`

Source: `data-model/04-planning-views-content.md` (reconciliation R12). Table format, legends and snapshot types are those of `catalogs/events.md` section 3.0: columns **Event** | **Trigger · emitter** | **Payload extras · `updated_from`** | **Vis** | **WH** | **NT · RL** | **Other** | **Keys** (`IK · OS · Store`). Entity snapshots `ProjectSnap`, `CycleSnap` are the catalogue's. Every row below is written in the same transaction as the change with one `outbox` row and (for the entity rollups) one `change_log` row, allocating `sync_id` from `workspace_sync` (events.md 1.4). Store `planning_events` is the history table of `04-planning-views-content.md` section 14a (`entity_kind` in brackets).

Totals: **17 new events** (section A) plus **8 payload enum extensions** to existing events (section B; P04 added 3, F11 added 1). The S1 events `security_level.*`, `issue.security_level_changed` and `security.override_used` are owned by 02/06 and are not defined here (checked: not present in this file before P04).

## A. New events

### A.1 Project, milestone, release (emitter module `planning`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `project_label.created` | create project label in Admin > Labels or inline in project editor | `label {id, name, color, description?, sort_key}` | I | — | — | RT | V · W · `planning_events` [project] |
| `project_label.updated` | rename, recolour, reorder, archive | `label …` · `{name, color, description, sort_key, archived_at}` | I | — | — | RT | V · W · `planning_events` [project] |
| `project_label.deleted` | delete or merge into another label | `label_id, merged_into_label_id?, project_count int` | I | — | — | RT | V · W · `planning_events` [project] |
| `project_template.created` | save template or "create from project" | `template {id, name, team_id?, is_default, definition_schema_version int}` | I | — | — | CI AU | V · W · AL |
| `project_template.updated` | edit definition, set default | `template …` · `{name, definition, is_default}` | I | — | — | CI AU | V · W · AL |
| `project_template.deleted` | delete | `template_id` | I | — | — | CI AU | V · W · AL |
| `milestone.reached` | counters consumer sees `completed_count = scope_count` (and scope > 0), or manual complete; reverse transition does not emit | `milestone_id, project_id, reached_at ts, scope_count int, completed_count int` | I | →Milestone/update | NT: project_update (project members, subscribers) | RT AN | V · P · `planning_events` [milestone] |
| `release.notes_unpublished` | unpublish release notes page | `release_id, previous_audience enum(internal,customers,link), published_at ts` | C:P-RELNOTES (audience was customers/link: page removal) | →Release/update | — | PS RT | V · T · `planning_events` [release] |
| `release.notes_announced` | announce to Slack/Teams/email after publishing (separate step, repeatable per channel) | `release_id, channel enum(slack,teams,email), channel_route_id?, recipients_count int, announced_at ts` | I | — | NT: release_notes (customer contacts, only for channel email and audience customers) | RT | A · T · `planning_events` [release] |

### A.2 Views, dashboards, analytics (emitters `views`, `dashboards`, `rollups`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `view.restored` | undo delete of a saved view (30-day trash) | `view {id, name, entity_type enum(issue,project,customer), scope enum(personal,team,workspace), team_id?, owner_id, version}` | I | — | — | RT | V · E · `planning_events` [view] |
| `dashboard.cloned` | "Duplicate", clone of a builtin, or provisioning of a role template (`dashboard_role_templates`, idempotent per owner and source) | `dashboard {id, name, scope, owner_id, layout json, version}, cloned_from_id, via enum(duplicate,builtin,role_template), role_id?` | I | — | — | RT | A · E · `planning_events` [dashboard] |
| `rollup.failed` | analytics rollup job exhausted retries or `analytics_watermarks.status='error'` for more than 3 intervals | `rollup enum(daily_issue_stats,daily_issue_stats_team,daily_issue_stats_by_label,daily_issue_stats_by_customer,daily_issue_level_counts,daily_time_stats,sla_stats_daily,cycle_snapshots,project_snapshots,counters), period?, error_code str, attempt int, job_id` | I | — | NT: system_notice (admins) | — | N · J · OB |

### A.3 Documents and knowledge base (emitter module `content`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `document.locked` | admin locks a document read-only (`collab_state='locked'`); open rooms receive close code 4403 for writers | `document_id, locked_by uuid, reason str?` | I | →Document/update | — | RT IX AU | V · E · `planning_events` [document] |
| `document.unlocked` | admin unlocks | `document_id, unlocked_by uuid` | I | →Document/update | — | RT IX AU | V · E · `planning_events` [document] |
| `kb_site.updated` | edit public-site settings, languages, SEO, layout, domain (verification result included) | `site {is_public_enabled bool, public_slug str, custom_domain str?, domain_verified bool, default_language str, enabled_languages str[], content_version int, version int}` · changed fields | I | — | — | CI AU PS | V · W · AL |
| `kb_site.published` | public site switched on, or `content_version` bumped by a publish that changes the rendered site (debounced 60 s) | `content_version int, reason enum(enabled,content_changed,settings_changed)` | I | — | — | PS | N · W · OB |
| `kb_article.inserted_in_reply` | agent inserts an article link or excerpt into a comment through the composer (`kb.read` search panel); feeds `kb_article_stats_daily.inserted_in_replies` | `article_id, comment_id, issue_id, mode enum(link,excerpt), user_id` | I | — | — | AN | A · E · OB |

## B. Payload enum extensions to catalogue events (no new names)

| Event (catalogue section) | Extension | Reason |
|---|---|---|
| `favorite.added`, `favorite.removed` (3.12) | `favorite.target_type` also `cycle`, `kb_article`, `customer`, `roadmap` (catalogue: issue, view, project, dashboard, team, document) | `favorites.target_type` of `data-model/04` section 10.1 |
| `share_link.created` (3.12) | `link.resource_type` also `document`; catalogue value `issue` is not produced in v1 (issue sharing is `issue_share.created`, 01) and `link.restricted_customer_id` is the `restrict_customer_id` column | share links on documents (customer sharing of documents is off in v1, D-plan-5; the link principal is a guest) |
| `rollup.recomputed` (3.12) | `rollup` enum becomes `daily_issue_stats,daily_issue_stats_team,daily_issue_stats_by_label,daily_issue_stats_by_customer,daily_issue_level_counts,daily_time_stats,sla_stats_daily,cycle_snapshots,project_snapshots,counters` (`daily_issue_level_counts` is the S1 hidden-count rollup, `data-model/04` 12.10): the catalogue's `sla_stats` is renamed `sla_stats_daily` (the table defined in 12.5) and `time` is `daily_time_stats` | S1; same names as `rollup.failed` and `analytics_watermarks.rollup` |
| `report_run.completed` (3.12) | payload extra `hidden {state enum(shown,off,unavailable,not_applicable), restricted_total_hidden_widgets int}` where the count is the number of widgets of the run that carried a non-null `hidden_count`; never the counts themselves | S1: scheduled reports run as `run_as_user_id`; ops can see that annotations were rendered without the numbers entering the event (payload may be webhooked) |
| `issue.security_level_changed` (02, S1) as consumed here | no payload change; this domain consumes it as a **dirty marker** for `daily_issue_stats*`, `daily_issue_level_counts`, `sla_stats_daily`, `daily_time_stats`, `cycle_snapshots`, `project_snapshots` (old and new level, old and new dates) and to purge `analytics_cache` of the workspace; requires payload `from_level_id`, `to_level_id` (02 owns) | S1 rollups (`data-model/04` 12.10) |
| `share_link.accessed` (3.12) | payload extra `restricted_excluded bool`: true when the target's query had at least one restricted row removed by the predicate; the count is never stored (links never expose restricted issues, P04.3) | internal audit that the exclusion ran; sampled like the event |
| `job.started` `kind` (3.23) | add `release_announce` (job `planning.release_announce`; `cycle_rollover` and `release_move` already exist) | F11 R-F11-11: announce of release notes is a user-visible job |
| `comment.created|updated|deleted|resolved|unresolved` (3.2) | `comment.target_type='document'` rows are produced by table `document_comments` (domain 04), not `comments` (02); `issue_id` is null, store is `document_comments` | 02's `comments` is issue-bound |

## C. Consumers and mapping notes for existing events used by domain 04

- Counters/rollups: `events-rollups` consumes `issue.completed|canceled|reopened|parent_changed|cycle_changed|project_changed|milestone_changed|estimate_changed|created|deleted`, `cycle.*`, `capacity.updated` (catalogue 5.1) and writes `projects/milestones/cycles/versions` counters, `cycle_snapshots`, `project_snapshots`; it emits `milestone.reached`, `project.progress_recomputed`, `cycle.snapshot_taken`.
- `events-analytics` consumes issue events and `worklog.*`; `sla_stats_daily` is owned by 04 (S1, `data-model/04` 12.5): the same consumer treats `issue_sla.set|met|breached|at_risk|stopped|due_changed` (05, catalogue 3.14) and `issue.deleted|restored|moved|priority_changed|customer_changed|primary_assignee_changed` as dirty markers only (no payload value is added to a count); 05 adds no event for it.
- `view-matcher` (`dq-events-views`) emits `view.new_match`; `public-site` (`dq-events-publish`) consumes `kb_site.published`, `kb_article.published|unpublished|updated|deleted`, `kb_category.*`, `release.notes_published|notes_unpublished`, `share_link.*`.
- Webhook resource types: `Project`, `Milestone`, `ProjectUpdate`, `Cycle`, `Release`, `Document`, `KbArticle` as in catalogue 4.1; none of the rows above add a webhook resource.
