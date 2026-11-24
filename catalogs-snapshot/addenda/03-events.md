# Addendum 03: events added by `data-model/03-workflow-fields-config.md`

Same table format as `catalogs/events.md` section 3 (columns: Event, Trigger · emitter, Payload extras · `updated_from`, Vis, WH, NT · RL, Other, Keys; codes per catalogue 3.0). All rows are emitted by module `workflow` or `fields` (admin config), visibility internal, no webhook, no rule trigger. The base envelope (section 2) applies; the payload column lists the `payload` beyond the entity snapshot as typed fields (`?` optional). Every row writes `AL` (audit) and `change_log` where `RT`/`CI` is listed.

## A. New events (17)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `workflow.archived` | archive an unused workflow (blocked while a `team_issue_types` row or `teams.default_workflow_id` uses it) · `workflow` | `workflow_id uuid, name str` | I | — | — | CI AU | V · W · AL |
| `workflow.restored` | restore archived workflow · `workflow` | `workflow_id uuid, name str` | I | — | — | CI AU | V · W · AL |
| `status_deletion.planned` | `POST /v1/statuses/{id}/delete-plan` creates `status_deletion_plans` row · `workflow` | `plan_id uuid, status_id uuid, workflow_id uuid, issue_count int, replacements [{issue_type_id uuid?, to_status_id uuid}], confirm_category_change bool` | I | — | — | AU | N · W · AL |
| `status_deletion.failed` | batch job failed or cancelled · `workflow` | `plan_id uuid, status_id uuid, moved_count int, failed_count int, error str, job_id uuid` | I | — | NT: system_notice (admin who requested) | AU | N · W · AL |
| `issue_type.team_updated` | workflow rebinding, default template or SLA policy override of a `team_issue_types` row changed (publish) · `workflow` | `type_id uuid, team_id uuid, workflow_id uuid, default_template_id uuid?, sla_policy_id uuid?, position int` · `{workflow_id, default_template_id, sla_policy_id, position}` | I | — | — | RT CI AU | A · T · AL |
| `field.indexed` | expression index on `issues.custom->>'<id>'` built or dropped by job `fields.index_build` · `fields` | `field_id uuid, indexed bool, job_id uuid` | I | — | — | CI AU | N · W · AL |
| `field.change_failed` | convert/backfill job failed or was rolled back · `fields` | `field_id uuid, kind enum(convert,backfill), outcome enum(failed,rolled_back,expired), processed int, failed int, job_id uuid, error str?` | I | — | NT: system_notice (admin) | AU | N · W · AL |
| `team_role_default.updated` | role-field default people of a team changed (Team settings > Defaults) · `fields` | `team_id uuid, field_id uuid, issue_type_id uuid?, user_ids uuid[]` · `{user_ids}` | I | — | — | CI AU | N · T · AL |
| `project_role_default.updated` | role-field default people of a project changed · `fields` | `project_id uuid, field_id uuid, user_ids uuid[]` · `{user_ids}` | I | — | — | CI AU | N · P · AL |
| `workspace_domain.added` | custom domain added (pending verification) · `platform` | `domain_id uuid, hostname str, purpose enum(app,customer_links,email), verification_method enum(txt,cname)` | I | — | — | AU | N · W · AL |
| `workspace_domain.activated` | certificate issued and host routed · `platform` | `domain_id uuid, hostname str` | I | — | NT: system_notice (admins) | CI AU | N · W · AL |
| `workspace_domain.removed` | domain removed or disabled · `platform` | `domain_id uuid, hostname str` | I | — | — | CI AU | N · W · AL |
| `blueprint.archived` | archive a custom blueprint · `workflow` | `blueprint_id uuid, key str` | I | — | — | AU | V · W · AL |
| `blueprint.apply_failed` | apply/merge aborted (validation, entitlement, 06 seeder error); transaction rolled back, row logged in `workspace_blueprint_applications` with `status='failed'` · `workflow` | `blueprint_id uuid, version int, mode enum(creation,additive), error_code str, conflicts int` | I | — | NT: system_notice (admin who applied) | AU | N · W · AL |
| `setting.locked` | a higher scope locks a setting key · `workflow` | `key str, scope_type enum(workspace,team,role), scope_id uuid, ignored_override_count int` | I | — | — | CI RT AU | V · W · AL |
| `setting.unlocked` | lock removed · `workflow` | `key str, scope_type enum(workspace,team,role), scope_id uuid` | I | — | — | CI RT AU | V · W · AL |
| `ui_string.overridden` | instance operator sets or removes a catalogue string override for a workspace (not exposed to workspace admins) · `platform` | `key str, language str, action enum(set,removed), reason str?` (value not in payload) | I | — | — | AU | N · W · AL |

## B. Catalogue errata requested by domain 03 (no new rows; owners of `catalogs/events.md` apply)
| Event | Correction | Reason |
|---|---|---|
| `status.created` / `status.updated` / `status` snapshot | remove `pauses_sla bool`; the `SLA (pause flag)` consumer on `status.updated` becomes: pause toggles are `changed:["sla_pause"]` written through 05 `sla_pause_rules` | R3 (`statuses.pauses_sla` dropped); `status.created` payload also gains `customer_label json?`, `system_key enum(duplicate,reopen_target)?` (R24, 02 request) and replaces `is_duplicate bool` by `system_key` |
| `gate.created.type` enum | add `comment_required` (`required_fields,role_in,pr_merged,comment_required`) | gate registry (06 must seed it) |
| `setting.updated.scope_type` enum | extend to `workspace,team,role,user,project,instance_default` | settings framework scopes `role` and `user` (3.30); user-scope writes emit it with `scope_id` = user id and `RT (user channel)` instead of workspace broadcast |
| `config_version.published.version.kind` enum | keep `workflow,fields,roles,rules` (`kind` is the target domain); a blueprint additive apply emits one `config_version.published` per touched domain plus `blueprint.applied`. Do not add `blueprint` to this enum | R23 (`config_drafts.domain='blueprint'` is a draft kind only; `config_versions.domain` has no `blueprint`) |
| `blueprint.applied.mode` enum | confirmed `creation,additive` (03 uses the same values in `workspace_blueprint_applications.mode`) | consistency |
| `issue_type.team_enabled` | add `position int, default_template_id uuid?, sla_policy_id uuid?` to payload | `team_issue_types` columns (R2) |

## C. Events removed from 03's first draft (not in catalogue, not added)
`workflow.published`, `workflow_transition.created|updated|deleted`, `status_deletion.started|completed`, `field_option.*`, `field_config.reset|recomputed`, `field_change_job.*`, `workspace_regional.updated`, `workspace_language.*`, `setting.changed|reset`, `config_draft.created|updated`, `config.published|restored`, `blueprint.version_created`, `domain.verified|failed`, `team_issue_type.enabled|disabled|updated`, `status_visibility.updated`, `field.type_changed`: each mapped to a catalogue event (see 03 section 8).

## D. Interview patch P03 (Nov 17): check result, no new rows
Checked against `catalogs/events.md` and addenda 01-06: P03 needs no new events. Settings changes (`customers.show_*`, `security.*`, `retention.*`, `rules.*`) emit existing `setting.updated` and `setting.locked|unlocked` (section A). Unsigned blueprint import is logged by catalogue `blueprint.imported` (`signature_valid bool`; `false` = "unverified"). S1 events (`security_level.*`, `issue.security_level_changed`, `security.override_used`) are owned by 02; voucher, retention-cleanup and billing events by 06.

## E. F-doc requests (Nov 17): check result and errata
New events: none. Settings changes for the keys added in `data-model/03` 3.29.1 (including `team.inherit.*`, `triage.*`, `home.*`, `docs.*`, `notify.*`, `sync.*`, `ui.*`) emit the existing `setting.updated`, `setting.locked`, `setting.unlocked`.

| Event | Correction | Reason |
|---|---|---|
| `user_prefs.updated.keys` enum | add `home_layout`, `my_issues_state`, `default_home`, `default_home_ref_id` (F09 addendum lists the first three) | new `user_prefs` columns and `default_home_ref_id` (03 3.34) |
| `issue_type.team_enabled`, `issue_type.team_updated` | trigger is an **immediate** write (own endpoint, one transaction with `config.bump(workflow)`), not a workflow publish; `issue_type.team_updated` text "(publish)" is wrong | F06 D-F06-4 accepted in 03 3.6 |
| `status.visibility_changed` | emitted immediately by `PUT /v1/statuses/{id}/visibility`, not at workflow publish | F06 D-F06-4, 03 3.7 |
| `field.created`, `field.updated`, `field.archived`, `field.restored` | emitted immediately (definitions and options are not in the `fields` draft) | F06 D-F06-2, 03 3.9 |
| `setting.updated` | `old`/`new` are never logged for keys with `is_sensitive` (`security.log_probes`, `embed.allowed_hosts`, `reports.allow_external_emails`, `bi.expose_user_names`, `attachments.blocked_extensions_extra`); payload carries `key` and `changed=true` only | new sensitive keys |
