# Addendum F06: permission atoms for `features/F06-workflow-fields-gates.md`

**No new atoms.** Every operation of F06 maps to an existing atom of `catalogs/permissions.md` (sections 2.5 and 2.6) or `addenda/03-permissions.md`. This file records the operation-to-atom mapping and two plan-limit clarifications so the catalogue owners can verify it.

## A. Operation to atom mapping (all atoms must pass)

| Operation | Atoms | Notes |
|---|---|---|
| list/read workflows, statuses, allowed moves | `workflow.read` | customers/guests may call `GET /v1/teams/{id}/transitions` (own allowed moves only, hidden statuses and internal gate details stripped) |
| edit workflow draft (statuses, colours, categories, defaults, customer label) | `workflow.edit` | |
| edit transitions, per-transition ACL | `workflow.transitions.edit` | in addition to `workflow.edit` for the draft |
| add/edit/remove gates | `gate.manage` (+ `gate.read` to view) | entitlement `gates` |
| SLA pause toggle | `workflow.edit` + `sla.policy.manage` | entitlement `sla`; toggle hidden without it |
| publish / restore version / discard draft | `workflow.publish` (+ `config.version.restore` for restore, `config.version.read` for lists) | entitlement `draft_publish` (Plus+); below Plus the PATCH auto-publishes and requires `workflow.publish` too |
| delete plan (create, execute, cancel) | `workflow.status.delete` (+ `workflow.publish` to complete a draft that removes the status) | |
| status visibility | `workflow.status.visibility.manage` | team scope |
| team issue types (enable, map workflow, template, SLA policy) | `issue_type.enable` (+ `team.settings.workflow.edit` when changing the team default workflow) | |
| issue types admin | `issue_type.manage`, `issue_type.read` | entitlement `issue_types_custom` for create/edit beyond the seeded set |
| override a failing gate | `gate.override` | |
| fields catalogue read | `field.definition.read` | |
| create/edit/archive custom field, options, index flag | `field.definition.manage` (+ `role_field.manage` when `is_role_field`) | entitlement `custom_fields` |
| convert | `field.convert` (+ `field.definition.manage`) | |
| backfill | `field.backfill` | |
| usage report | `field.usage.read` | |
| matrix read | `field.config.read` | |
| matrix edit/validate/discard | `field.config.edit` | |
| matrix publish / restore | `field.config.publish` / `config.version.restore` | |
| create-config / field-config | `field.config.read` + per-field `field.<key>.view`/`.edit` | |
| role defaults | `role_field.defaults.manage` | |

## B. Plan-limit clarifications (entitlement keys exist; limit values are F06 defaults, 06 owns the registry)

| Key | Free | Pro | Plus | Enterprise |
|---|---|---|---|---|
| `custom_fields.max` | 10 | 50 | 200 | 200 |
| `gates.max` (live enabled gates per workspace) | 3 | 25 | 200 | unlimited (hard cap 2000) |
| `workflows.max` | 1 | 10 | 50 | 200 |
| `statuses.per_workflow.max` | 30 | 30 | 30 | 30 |
| `draft_publish` | no (auto-publish) | no | yes | yes |
