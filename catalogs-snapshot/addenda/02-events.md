# Addendum: events from domain 02 (issues-core)

Additions to `catalogs/events.md` section 3 (reconciliation R12). Same table format and legend as events.md section 3.0. Sixteen events (five from the Nov 16 pass plus eleven from the Nov 17 interview patches: S1 issue security levels, file retention importance) and two catalogue enum extensions; every other event name used by `data-model/02-issues-core.md` already exists in the catalogue (`gate.bypassed` covers the importer bypass, `issue.completed`/`issue.canceled` replace "resolved").

## A. Issue (store `IE`, default OS `I`), extends events.md 3.1

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `issue.triage_entered` | issue enters the triage queue: created in a `triage`-category status, intake from email/form/Slack/portal with triage on, reopened into triage, or moved to another team whose default status is `triage`; `issues` | `reason enum(created,intake,reopened,moved,manual)`, `intake_source_id uuid?`, `entered_at ts` · `{triage_state}` | I | →Issue/update | NT: system_notice (triage assignees, per their notification preferences) · RL: issue_updated | SLA (start triage clock, 05), AN, VM | N · I · IE |

Payload schema (`extras`, JSON Schema 2020-12 fragment):
```json
{
  "type": "object",
  "required": ["reason", "entered_at"],
  "properties": {
    "reason": {"enum": ["created", "intake", "reopened", "moved", "manual"]},
    "intake_source_id": {"type": ["string", "null"], "format": "uuid"},
    "entered_at": {"type": "string", "format": "date-time"}
  },
  "additionalProperties": false
}
```
Consumers: webhook rollup (`Issue/update`), SLA (05 starts the `triage` metric timer), analytics, view matcher. Idempotency key `N` (`issue.triage_entered:<issue_id>:<sync_id>`). Ordering scope `I`. Retention: `issue_events` for the life of the issue. Customer visibility: internal (customers never see triage state).

## B. Comment (store `IE`), extends events.md 3.2

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `comment.restored` | restore a soft-deleted comment inside its 30-day window (admin or author, `Mod+Z` on the delete toast); `comments` | `comment CommentSnap`, `restored_by uuid`, `deleted_at ts` · `{deleted_at}` | C:P-COMMENT (external comments only; customer audience sees a `create`) | Comment/create (default audience), Comment/update when `include_internal` | NT: none (no re-notification) · RL: comment_added is **not** fired | RT IX SY | V · I · IE |

Payload schema (`extras`):
```json
{
  "type": "object",
  "required": ["comment", "restored_by", "deleted_at"],
  "properties": {
    "comment": {"$ref": "#/$defs/CommentSnap"},
    "restored_by": {"type": "string", "format": "uuid"},
    "deleted_at": {"type": "string", "format": "date-time"}
  }
}
```
Consumers: realtime (`RT`), search index (`IX`), sync-out (`SY`), webhook (`Comment/create` for external audience). The rules consumer ignores it so a restore cannot re-trigger a comment rule. Idempotency key `V` (`comment.restored:<comment_id>:<entity_version>`). Ordering `I`. Retention with the issue.

## C. Resolution (config, store `AL`), new section next to 3.5

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `resolution.created` | resolutions admin (add resolution or triage decline reason); blueprint apply; `issues` | `resolution {id, kind enum(resolution,decline_reason), key, name_i18n, system_key?}` | I | — | — | RT CI AU | V · W · AL |
| `resolution.updated` | rename, reorder, change `system_key`; `issues` | `resolution …` · changed fields | I | — | — | RT CI AU | V · W · AL |
| `resolution.archived` | archive (hidden from pickers, existing issues keep it); `issues` | `resolution_id uuid, in_use_issue_count int` | I | — | — | RT CI AU | V · W · AL |

Payload schema (`resolution`):
```json
{
  "type": "object",
  "required": ["id", "kind", "key", "name_i18n"],
  "properties": {
    "id": {"type": "string", "format": "uuid"},
    "kind": {"enum": ["resolution", "decline_reason"]},
    "key": {"type": "string", "pattern": "^[a-z][a-z0-9_]{1,31}$"},
    "name_i18n": {"type": "object", "additionalProperties": {"type": "string"}},
    "system_key": {"enum": ["duplicate", "done", "declined", null]}
  }
}
```
Consumers: realtime invalidation, config cache invalidation (`CI`), audit row (`AU`, level `log`). No webhook, no notification, no rule trigger. Ordering `W`. Retention follows `audit_log`.

---
# Nov 17 additions (interview patches P02: S1 issue security levels, retention importance)

Checked against `catalogs/events.md` and addenda 01 to 06 on Nov 17: none of the names below is defined there; addenda 01, 03, 04, 05 only reference `security_level.*`, `issue.security_level_changed` and `security.override_used` as owned by 02 (04 consumes `from_level_id`/`to_level_id`, honoured above). Envelope, legend and key letters as in events.md 3.0. `AU` = also writes an `audit_log` row in the same transaction (hash chain); `SIEM` = included in the SIEM stream (06). Customers never receive any of these events.

## D. Issue security level change (store `IE`), extends events.md 3.1

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `issue.security_level_changed` | admin sets, changes or removes the level (issue sidebar chip, bulk set level, `PATCH /v1/issues/{id}` with `security_level_id`), cascade to sub-issues, level on merge, import mapping, undo of a level change; `issues` | `from_level_id uuid?`, `to_level_id uuid?`, `from_level_key str?`, `to_level_key str?`, `cascade enum(none,children)`, `cascaded_from_issue_id uuid?`, `removed_subscriber_ids uuid[]`, `reason str?`, `via enum(manual,cascade,bulk,merge,import,undo)` · `{security_level_id}` | I | `—` by default; delivered as `Issue/update` **only** to webhooks with `include_restricted` that can see the level (either side non-null counts as restricted) | NT: system_notice (owners of the old and the new level; never the subscribers who lost access) · RL: issue_updated (rule actions that leave the workspace are blocked for restricted issues, S-11) | RT (drop `issue:{id}` channel for users who now fail the predicate) IX (re-index with level) AN SY (sync-out refuses to lower restriction) VM AU | V · I · IE |

Payload schema (`extras`):
```json
{
  "type": "object",
  "required": ["from_level_id", "to_level_id", "cascade", "via", "removed_subscriber_ids"],
  "properties": {
    "from_level_id": {"type": ["string", "null"], "format": "uuid"},
    "to_level_id": {"type": ["string", "null"], "format": "uuid"},
    "from_level_key": {"type": ["string", "null"]},
    "to_level_key": {"type": ["string", "null"]},
    "cascade": {"enum": ["none", "children"]},
    "cascaded_from_issue_id": {"type": ["string", "null"], "format": "uuid"},
    "removed_subscriber_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}, "maxItems": 500},
    "reason": {"type": ["string", "null"], "maxLength": 500},
    "via": {"enum": ["manual", "cascade", "bulk", "merge", "import", "undo"]}
  },
  "additionalProperties": false
}
```
`updated_from`: `{"security_level_id": "<uuid|null>"}` (equals `from_level_id`; 04 reads `from_level_id` and `to_level_id` as dirty-marker input). The `audit_log` row stores `before/after` `{security_level_id, key, name}`. Idempotency key `V` (`issue.security_level_changed:<issue_id>:<entity_version>`). Ordering `I`. Retention: `issue_events` for the life of the issue; the audit row per plan audit retention. Customer visibility: none (internal only, even for dynamic customer-admin members). Consumer rule (S-11, binding for 06): any event whose `payload.ctx.security_level_id` or `updated_from.security_level_id` is non-null is a **restricted event** and is delivered to webhooks, chat routes, email and the SIEM only under the restricted delivery rules.

## E. Security level configuration (store `AL` = `audit_log`, no `issue_events` row), new section next to 3.5

Common payload: `level {id uuid, key str, name_i18n obj, color str, is_active bool}`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `security_level.created` | admin creates a level; blueprint apply seeds one; `issues` | `level …`, `source enum(ui,api,blueprint,import)` | I | — | NT: system_notice (workspace Owners) | RT CI AU | V · W · AL |
| `security_level.updated` | name, description, colour, icon, order, owners changed, level reactivated (`is_active` true); `issues` | `changes [{key enum(name,description,color,icon,position,owners,is_active), old json, new json}]` · `{changed keys}` | I | — | — | RT CI AU | V · W · AL |
| `security_level.archived` | admin archives a level (stays enforced on its issues); `issues` | `level …`, `in_use_issue_count int`, `default_rule_count int` | I | — | NT: system_notice (level owners) | RT CI AU | V · W · AL |
| `security_level.member_added` | admin or level owner adds a user, group, role or dynamic subject; blueprint apply; `issues` | `level_id uuid, subject {type enum(user,group,role,dynamic), id uuid?, dynamic_kind enum(reporter,assignees,customer_admins_of_issue_customer)?}, added_by uuid, effective_user_count int?` | I | — | NT: system_notice (level owners, when the actor is not an owner) | RT CI AU SIEM | V · W · AL |
| `security_level.member_removed` | removal of a subject, or cause cleanup (group archived, role deleted) | `level_id uuid, subject {…as above}, removed_by uuid?, cause enum(manual,group_archived,role_deleted,member_removed)` | I | — | — | RT CI AU SIEM | V · W · AL |
| `security_default.set` | admin sets or changes a default rule (team, project, issue type); `issues` | `rule {id, scope_type enum(team,project,issue_type), scope_id uuid, level_id uuid}` · `{level_id}` | I | — | — | RT CI AU | V · W · AL |
| `security_default.removed` | admin removes a default rule | `rule_id uuid, scope_type, scope_id uuid, level_id uuid` | I | — | — | RT CI AU | V · W · AL |

Payload schemas:
```json
{
  "$defs": {
    "Level": {"type": "object", "required": ["id", "key", "name_i18n", "is_active"],
      "properties": {"id": {"type": "string", "format": "uuid"}, "key": {"type": "string", "pattern": "^[a-z][a-z0-9_]{1,31}$"},
        "name_i18n": {"type": "object", "additionalProperties": {"type": "string"}},
        "color": {"type": "string"}, "is_active": {"type": "boolean"}}},
    "Subject": {"type": "object", "required": ["type"],
      "properties": {"type": {"enum": ["user", "group", "role", "dynamic"]},
        "id": {"type": ["string", "null"], "format": "uuid"},
        "dynamic_kind": {"enum": ["reporter", "assignees", "customer_admins_of_issue_customer", null]}}}
  }
}
```
(`security_level.created|updated|archived` payload = `{"level": Level, ...extras}`; member events = `{"level_id", "subject": Subject, ...}`; default events as in the table, `scope_id` is the team, project or issue type id.)
Consumers: realtime invalidation of the admin page, config cache invalidation (`CI`: bumps `authz_version`, so membership edits take effect on the next request), audit row (`AU`, level `security` for member and default events, `log` for the rest), SIEM for member events. No webhook, no rule trigger. Ordering `W`. Retention follows `audit_log`.

## F. Security access audit (store `AL`), new section

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `security.override_used` | a holder of `security.level.override` (Owners; Admins when setting `security.admins_see_all` is true) receives at least one restricted row they would not have seen without the override: single GET, list/search page, export, dashboard drill-down, API; aggregated per (actor, resource kind, level) per 15 minutes, first use per session is immediate; `issues` | `actor_id uuid, via enum(owner,admin_setting), resource enum(issue_get,issue_list,search,export,dashboard,api,mcp), level_ids uuid[], issue_count int, first_issue_id uuid?, window_start ts, window_end ts, request_id str?` | I | — | — | AU SIEM | N · W · AL |
| `security.access_denied_probe` | optional, off by default (setting `security.log_probes`): a non-member asked for the key or id of an existing restricted issue (the response was 404); emitted after the response from the outbox, rate limited to 1 per (actor, issue) per hour and 60 per actor per hour; `issues` | `actor_id uuid, member_type enum(internal,customer,guest), issue_id uuid, level_id uuid, route str, ip_hash str?` | I | — | — | AU SIEM | N · W · AL |

Payload schemas:
```json
{
  "override_used": {"type": "object", "required": ["actor_id", "via", "resource", "level_ids", "issue_count", "window_start", "window_end"],
    "properties": {"actor_id": {"type": "string", "format": "uuid"}, "via": {"enum": ["owner", "admin_setting"]},
      "resource": {"enum": ["issue_get", "issue_list", "search", "export", "dashboard", "api", "mcp"]},
      "level_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}},
      "issue_count": {"type": "integer", "minimum": 1}, "first_issue_id": {"type": ["string", "null"], "format": "uuid"},
      "window_start": {"type": "string", "format": "date-time"}, "window_end": {"type": "string", "format": "date-time"},
      "request_id": {"type": ["string", "null"]}}, "additionalProperties": false},
  "access_denied_probe": {"type": "object", "required": ["actor_id", "member_type", "issue_id", "level_id", "route"],
    "properties": {"actor_id": {"type": "string", "format": "uuid"}, "member_type": {"enum": ["internal", "customer", "guest"]},
      "issue_id": {"type": "string", "format": "uuid"}, "level_id": {"type": "string", "format": "uuid"},
      "route": {"type": "string", "maxLength": 200}, "ip_hash": {"type": ["string", "null"]}}, "additionalProperties": false}
}
```
Consumers: `audit_log` (hash chain, level `security`), SIEM stream, audit page (`security.audit.read`). The idempotency key `N` is `security.override_used:<actor_id>:<resource>:<window_start>`. Never webhooked, never notified: telling the actor or an observer that a probe was logged would leak existence. Retention follows `audit_log`; the probe event stores the issue id (not the key text) so the row itself does not allow reconstruction by non-admins.

## G. File retention importance (store `files`), extends events.md 3.3

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `file.importance_changed` | admin marks files `not_important`, `keep` or back to `normal` (single or bulk "delete not important" preparation); `files` | `file_id uuid, from enum(normal,not_important,keep), to enum(normal,not_important,keep), marked_by uuid, size_bytes int, bulk_group_id uuid?` · `{importance}` | I | — | — | AU | N · E · `files` |

Payload schema: `{"type":"object","required":["file_id","from","to","marked_by"],"properties":{"file_id":{"type":"string","format":"uuid"},"from":{"enum":["normal","not_important","keep"]},"to":{"enum":["normal","not_important","keep"]},"marked_by":{"type":"string","format":"uuid"},"size_bytes":{"type":"integer"},"bulk_group_id":{"type":["string","null"],"format":"uuid"}},"additionalProperties":false}`. Consumers: audit (`AU`, level `log`), retention preview (06). Comments and issues have no importance and no event. The purge itself is 06's `retention.cleanup_executed` plus `file.deleted` with `reason=retention`.

## H. Catalogue enum extensions (no new event names)
| Event | Field | Added value | Why |
|---|---|---|---|
| `subscriber.removed` | `reason` (and `issue_subscribers.source` mirror stays unchanged) | `access_lost` | subscribers dropped by a security level change or a lost permission; payload also carries `via = security_level_change` |
| `issue.undo_applied` | `undo_of` | `security_level` | undo of a level change (`issue_undo_entries.op = 'security_level'`) |

## I. F-doc request deltas (no new event names; additive, consumers ignore unknown fields)
Source: `data-model/02-issues-core.md` section "F-doc requests resolved".

| Event | Field | Change | Why |
|---|---|---|---|
| `file.deleted` | payload extras | add `size_bytes int` (bytes freed; 0 when unknown) | F25 storage gauge reads `file.upload_completed.size_bytes` (+) and `file.deleted.size_bytes` (-); the F25 name `file.created` is not introduced, `file.upload_completed` is the creation event |
| `comment.created` | payload `CommentSnap` | add `sent_translation_lang str?` (set only when the agent sent a translated reply, `comments.sent_translation_*`); the translated text itself is never in the event | F24 R3 consumers (email send, audit) know a translation was sent without a join |
| `issue.status_changed` | `via` enum | add `status_deletion_plan` | F06 `SystemMoveStatus` (status deletion plan remap); events of a plan are system-actor rows under one `change_group_id` |
| `issue.field_changed` | payload extras | add optional `via enum(field_convert,field_rollback)` | F06 `SystemPatchCustom` (type conversion job and its rollback) |
| `issue.assignee_added` / `issue.assignee_removed` | `source` (added) / `reason` via payload | add `source` value `offboard` and payload `via='offboard'` on both | F02 `issues.ReassignOpen` (member offboarding), grouped by `change_group_id` |
| `issue.customer_changed` | payload extras | add optional `via enum(customer_merge,customer_merge_undo)` | F14 `RepointCustomer` / `SetCustomerForIDs` |

No new permission atoms were needed: every F-doc request addressed to 02 uses existing atoms (`translation.reply_preview`, `issue.bulk_update`, `import.create`, `import.bypass_gates`, `security.level.assign`, `attachment.*`, `worklog.*`).

## J. Owner-answer deltas (Nov 17, batches 6-8; no new event names)
| Event | Field | Added value | Why |
|---|---|---|---|
| `security_level.updated` | `changes[].key` | `no_external_translation` | D-F24-5: per-level switch that blocks external translation providers; audit level `security`, `old`/`new` are booleans |
| `translation.failed` | `error_code` | `blocked_security_level` | translation refused because the issue carries a level with `no_external_translation=true` (also `blocked_customer` from 05) |

Registration note for the open `file.created` citation: the name is not an event. The data-model text no longer spells it as an event; `file.upload_completed` (creation) and `file.deleted` stay the F25 storage-gauge inputs (section I).
