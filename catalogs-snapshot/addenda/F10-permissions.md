# F10 permissions addendum (projects and roadmap)

Checked against `catalogs/permissions.md` 2.8 and addenda 01 to 06 on Nov 17. F10 uses only existing atoms: `project.read|create|edit|delete|archive|member.manage|update.post|dependency.manage|resource.manage|template.manage`, `project.label.manage`, `project.update.manage`, `milestone.manage`, `roadmap.read|share.manage|export`, `role_field.defaults.manage`, `member.role.assign`, `field.definition.manage`, `rule.manage.team` (setting gated), `rule.create`. One new atom:

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `project.subscriber.manage` | Add or remove other people as subscribers of a project (own subscription needs only `project.read`) | workspace,team,project | - | internal | `core` | log | POST/DELETE /v1/projects/{id}/subscribers (other users); Subscribers popover |

Default grants (catalogue role codes): OW A, AD A, DV ·, DL A, QA ·, PM A, SA ·, SL ·, VW ·, CA ·, CU ·, GU ·.

Implication: `project.subscriber.manage` implies `project.read`.

Semantics clarified (no new atom):

| Atom | Clarification |
|---|---|
| `project.edit` `own_only` | the actor is `projects.lead_id` or `created_by_id` (members are not owners). Gates every field of `PATCH /v1/projects/{id}` including custom field values (`custom`), team set, labels, status, health, priority, dates, roadmap drag. |
| `project.update.post` `own_only` | editing or deleting your own update; others' updates need `project.update.manage`. |
| `roadmap.read` for `guest` | only through a live share link; the guest principal sees `visibility='customer_visible'` projects only. |
| `rule.manage.team` on a project | resource team set = all teams of the project; effective when `rules.leads_can_manage` is true for the project's primary team (see F10 section 7, RULE-41). |

## Batch 27 additions (initiatives, project statuses, release pipelines; Nov 24 2026)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `initiative.read` | See initiatives (needs setting `planning.initiatives_enabled`) | workspace | - | internal | `core` | none | GET /v1/initiatives |
| `initiative.create` | Create initiatives | workspace | - | internal | `core` | log | POST /v1/initiatives |
| `initiative.edit` | Edit initiative fields, assign projects, set status | workspace | - | internal | `core` | log | PATCH /v1/initiatives/{id} |
| `initiative.archive` | Archive and unarchive initiatives | workspace | - | internal | `core` | log | POST /v1/initiatives/{id}/archive |
| `initiative.delete` | Delete initiatives (projects are detached) | workspace | - | internal | `core` | log | DELETE /v1/initiatives/{id} |
| `initiative.update.post` | Post, edit and delete own initiative updates | workspace | - | internal | `core` | log | POST /v1/initiatives/{id}/updates |
| `initiative.update.manage` | Edit or delete initiative updates posted by others | workspace | - | internal | `core` | log | PATCH/DELETE /v1/initiatives/{id}/updates/{uid} (not own) |
| `project.status.manage` | Add, edit, reorder, replace and archive workspace project statuses | workspace | - | internal | `core` | log | /v1/project-statuses (write) |
| `release.pipeline.manage` | Manage release pipelines (later; entitlement `release_pipelines`) | workspace,team,project | - | internal | `releases` | log | /v1/release-pipelines (write; entitlement `release_pipelines` is checked in the service) |

Default grant matrix:

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `initiative.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `initiative.create` | A | A | · | A | · | A | · | · | · | · | · | · |
| `initiative.edit` | A | A | · | A | · | A | · | · | · | · | · | · |
| `initiative.archive` | A | A | · | A | · | A | · | · | · | · | · | · |
| `initiative.update.post` | A | A | · | A | · | A | · | · | · | · | · | · |
| `initiative.delete` | A | A | · | · | · | A | · | · | · | · | · | · |
| `initiative.update.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `project.status.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `release.pipeline.manage` | A | A | · | · | · | A | · | · | · | · | · | · |

```yaml
group: planning_addendum_f10_b27
atoms:
  - {id: "initiative.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD DV DL QA PM SA SL VW"}
  - {id: "initiative.create", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "initiative.edit", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "initiative.archive", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "initiative.update.post", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "initiative.delete", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "initiative.update.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "project.status.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "release.pipeline.manage", scopes: "WTP", conds: "-", mt: I, plan: releases, audit: log, grants: "OW AD PM"}
```

