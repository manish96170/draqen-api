# Addendum 03: permission atoms added by `data-model/03-workflow-fields-config.md`

Every other atom used by domain 03 already exists in `catalogs/permissions.md` (mapping in 03 section 9). One atom is missing.

## A. New atom (1)

Section 2.16 (`workspace`) row format: Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI).

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `workspace.settings.lock` | Lock or unlock a registry setting at workspace or team scope so lower scopes cannot override it (`settings.is_locked`); also mandatory-layout locks in `shell.layout` | workspace,team | - | internal | `core` | security | PUT /v1/workspace/settings/{key} `locked`, PUT /v1/teams/{id}/settings/{key} `locked`; lock icon on every setting row |

Implies (dependency map, section 4 of the catalogue): `workspace.settings.lock` requires `workspace.settings.edit` (workspace scope) or the matching `team.settings.<area>.edit` (team scope). Writing the value and setting the lock in one request needs both atoms.

## B. Default grants for the 12 built-in roles (matrix section 3.3 format)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `workspace.settings.lock` | A | A | · | · | · | · | · | · | · | · | · | · |

Rationale: locking constrains every lower scope (team admins, users), so it is held only by Owner and Admin like `workspace.settings.edit`; team owners lock nothing (a team admin cannot lock against their own workspace).

## C. Machine-readable seed (catalogue section 4 YAML shape)
```yaml
  - {id: "workspace.settings.lock", scopes: "WT", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
```
Dependency entry: `"workspace.settings.lock": ["workspace.settings.edit"]`.

## D. Mapping notes (no new atoms, recorded for the catalogue owners)
| 03 concept | Atom used | Note |
|---|---|---|
| Transition ACL editing, per-transition roles | `workflow.transitions.edit` | `workflow_transition_acl` writes |
| Status delete plan + execution | `workflow.status.delete` (+ `workflow.publish` for the draft step) | |
| Status customer label, SLA pause toggle | `workflow.edit` (pause toggle additionally needs `sla.policy.manage` in 05, because it writes `sla_pause_rules`) | R3 write-through; catalogue `workflow.edit` description already lists "SLA pause" |
| Business hours section of the regional editor | `workspace.regional.manage` + `sla.calendar.manage` | R10 write-through to 05 |
| Team default workflow, transition mode | `team.settings.workflow.edit` | |
| Team type enablement | `issue_type.enable` | `team_issue_types` |
| Role-field defaults (team/project) | `role_field.defaults.manage` | |
| Draft list/diff/history; restore | `config.version.read`, `config.version.restore` | there is no `config.draft.edit` atom; drafts need the domain edit atom |
| Instance branding row, `ui_string_overrides` | `instance.settings.manage` | |
| Resetting another user's shell layout | `workspace.settings.edit` | |

## C. Interview patch P03 (Nov 17): check result, no new atoms
No new atoms. Editing the new settings keys uses `workspace.settings.edit` / `team.settings.<area>.edit`, locking uses `workspace.settings.lock` (section A). `rule.manage.team` is owned by 01/06 (effective only when `rules.leads_can_manage` is true). S1 atoms (`security.level.*`, `security.default.manage`, `security.audit.read`) are owned by 02; `retention.cleanup` and `instance.*` atoms by 06 and 01.

## D. F-doc requests (Nov 17): check result, no new atoms
No new atoms. Key category -> atom mapping for the keys added to `data-model/03` 3.29.1: `team.inherit.*` -> `team.edit`; `triage.*` -> `team.settings.triage.edit` (team) / `workspace.settings.edit`; `defaults.*`, `issues.list.*`, `issues.create.*` -> `team.settings.defaults.edit`; `git.*` -> `team.settings.git.edit`; `docs.*`, `comments.*` -> `team.settings.collaboration.edit` (team) or `workspace.settings.edit`; `service_desk.*` -> `team.settings.servicedesk.edit`; all workspace-only keys (`views.*`, `notify.*`, `rt.*`, `sync.*`, `ui.*`, `dashboards.*`, `reports.*`, `bi.*`, `kb.*`, `embed.*`, `security.*`) -> `workspace.settings.edit`; `home.*` role/workspace defaults -> `workspace.settings.edit`. Immediate config writes (custom field defs and options, `team_issue_types`, `status_visibility`) keep their domain atoms (`field.definition.manage`, `issue_type.enable`, `workflow.status.visibility.manage`) with no draft atom (F06 D-F06-2/4).
