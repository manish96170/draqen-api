# Addendum 04 (planning, views, content): permission atoms missing from `catalogs/permissions.md`

Source: `data-model/04-planning-views-content.md` (reconciliation R12). Row format = catalogue section 2 (Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards). Grants use the catalogue's 12 role codes: OW owner, AD admin, DV developer, DL developer lead, QA qa, PM product manager, SA support agent, SL support lead, VW viewer, CA customer admin, CU customer user, GU guest. `A` allow, `C:o` allow with `own_only`, `·` not granted. **8 new atoms.** All are static atoms, none baseline, none instance-level.

## 1. Atom rows

### 1.1 Planning (`planning`, extends 2.8)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `project.label.manage` | Create, edit, archive, delete project labels (Admin > Labels, project label picker create-inline) | workspace | - | internal | `core` | log | /v1/project-labels |
| `project.update.manage` | Edit or delete project updates posted by others (own updates need only `project.update.post`) | workspace,team,project | - | internal | `core` | log | PATCH/DELETE /v1/projects/{id}/updates/{uid} (not own) |

### 1.2 Views, dashboards, documents, analytics (`content`, extends 2.9)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `view.create.shared` | Create team-scope or workspace-scope saved views and edit system views (personal views need only `view.create`) | workspace,team | - | internal | `core` | log | POST /v1/views with `scope` team or workspace; system view edit |
| `dashboard.template.manage` | Create and edit role dashboard templates and their auto-provisioning (`dashboard_role_templates`) | workspace | - | internal | `dashboards` | log | /v1/dashboard-templates |
| `doc.lock` | Lock or unlock a document read-only (admin/legal hold) | workspace,team,project | - | internal | `documents` | log | POST /v1/documents/{id}/lock, /unlock |
| `doc.share_link.manage` | Create and revoke token share links for documents | workspace,team,project | own_only | internal | `share_links` | security | /v1/documents/{id}/share-links |
| `doc.comment.moderate` | Delete or resolve document comments written by others (own comments need only `doc.comment`) | workspace,team,project | - | internal | `documents` | log | DELETE /v1/documents/{id}/comments/{cid}, resolve |
| `analytics.rebuild` | Trigger analytics rollup rebuild for a date range ("Data freshness" panel) | workspace | - | internal | `dashboards` | log | POST /v1/analytics/rebuild |

## 2. Default grant matrix (catalogue 3.x format)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `project.label.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `project.update.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `view.create.shared` | A | A | · | A | · | A | · | A | · | · | · | · |
| `dashboard.template.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `doc.lock` | A | A | · | · | · | · | · | · | · | · | · | · |
| `doc.share_link.manage` | A | A | · | A | · | A | · | A | · | · | · | · |
| `doc.comment.moderate` | A | A | · | A | · | A | · | · | · | · | · | · |
| `analytics.rebuild` | A | A | · | · | · | · | · | · | · | · | · | · |

The atom carries condition `own_only` (a document's author may manage links for it; matches `dashboard.share_link.manage`), roles above hold it unconditionally.

## 3. Machine-readable seed (catalogue section 4 grammar)

```yaml
group: planning_addendum_04
atoms:
  - {id: "project.label.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "project.update.manage", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "view.create.shared", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL"}
  - {id: "dashboard.template.manage", scopes: "W", conds: "-", mt: I, plan: dashboards, audit: log, grants: "OW AD PM"}
  - {id: "doc.lock", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "OW AD"}
  - {id: "doc.share_link.manage", scopes: "WTP", conds: "o", mt: I, plan: share_links, audit: security, grants: "OW AD DL PM SL"}
  - {id: "doc.comment.moderate", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "OW AD DL PM"}
  - {id: "analytics.rebuild", scopes: "W", conds: "-", mt: I, plan: dashboards, audit: log, grants: "OW AD"}
```

## 4. `requires` (catalogue 1.10 dependencies for the role editor)

| Atom | Requires |
|---|---|
| `project.label.manage` | `project.read` |
| `project.update.manage` | `project.update.post` |
| `view.create.shared` | `view.create`, `view.share` |
| `dashboard.template.manage` | `dashboard.create`, `dashboard.share` |
| `doc.lock` | `doc.edit` |
| `doc.share_link.manage` | `doc.read` |
| `doc.comment.moderate` | `doc.comment` |
| `analytics.rebuild` | `analytics.query` |

## 5. Name mapping (what the data-model file used before reconciliation, for reviewers)

| Earlier name in file 04 | Catalogue atom now used |
|---|---|
| `project.status.edit`, `project.milestone.manage` | `project.edit`, `milestone.manage` |
| `project.update.create`, `project.update.edit.own`, `project.update.delete` | `project.update.post`, (own via `own_only`), `project.update.manage` |
| `cycle.create`, `cycle.edit`, `cycle.delete`, `cycle.assign_issues` | `cycle.manage`, `issue.update` for assignment |
| `roadmap.share` | `roadmap.share.manage` |
| `view.create.team`, `view.create.workspace`, `view.share.link`, `view.pin.team` | `view.create.shared`, `view.share_link.manage`, `view.pin` |
| `dashboard.view`, `dashboard.schedule`, `dashboard.tv.create` | `dashboard.read`, `dashboard.schedule.manage`, `dashboard.share_link.manage` |
| `doc.move`, `doc.share.link`, `doc.comment.delete.own` | `doc.edit`, `doc.share_link.manage`, `doc.comment` |
| `kb.internal.read`, `kb.settings`, `kb.translate`, `kb.analytics.read` | `kb.read.internal`, `kb.public_site.manage`, `kb.author` + entitlement `translation`, `kb.feedback.read` |
| `customer.analytics.read`, `bi.read` | `analytics.query` at scope `customer`, `bi.access.manage` |
| `favorite.manage.own` | `me.favorites.manage` |

## 6. Interview patch P04 (Nov 17): security-level atoms consumed by domain 04, none added

Checked against `catalogs/permissions.md` and all `catalogs/addenda/*-permissions.md` before editing: the S1 atoms (`security.level.read`, `security.level.manage`, `security.level.assign`, `security.level.override`, `security.default.manage`, `security.audit.read`) are **owned by 02** (PCAT) and are not redefined here. Domain 04 adds **0 new atoms** for P04 (total stays 8). How 04 uses them:

| Atom (owner 02) | Use in domain 04 |
|---|---|
| `security.level.override` | Analytics `Viewer.Security.Override=true`: no level predicate in rollup queries, `hidden.state='not_applicable'` (`data-model/04` 12.10) |
| `security.level.read` | none for counts: membership in a level is not needed to see the scalar `hidden_count`; only the setting `security.show_hidden_counts` (03; default false, not launched, R2-S11) gates it. The count is available to every internal viewer of a dashboard and is never offered to customers, guests, share-link or TV principals |
| `analytics.query`, `dashboard.read`, `sla.report.read` (existing) | unchanged; the hidden count is computed inside the same permitted teams as the visible data (planner rule 4) |
| `export.view` (existing; 01 P01.4 default for Developer lead, Product manager, Support lead, Admin) | widget and scheduled CSV exports include the totals file (`<widget>.totals.csv`) for holders; exports are filtered by the exporter's access |
| `dashboard.template.manage`, `doc.share_link.manage` (this addendum) | unchanged; `doc.share_link.manage` can no longer produce a customer-org restricted link for documents (P04.2, check constraint in 8.1) |

Atoms that did not need a new row: viewing the hidden count needs no atom (setting-gated); changing it is `settings.manage` (03). If review wants an atom to read counts, add `analytics.hidden_count.read` (scopes `workspace`, member type internal, plan `dashboards`, default grants all internal roles) and `requires analytics.query`: not added (decision D-plan-14 context).
