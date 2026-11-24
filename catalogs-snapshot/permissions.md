# Permission atom catalogue (draft v0.1)

Status: draft for review. Owner: authorization (ADR-008). Binding name source for `data-model/*.md` ("permission atoms involved") and `catalogs/events.md` audit events.
Related: `adr/008-authorization.md`, `data-model/00-conventions.md` section 4, `ui/admin-access.md`, `12-api-conventions.md`, `16-editions-and-plans.md`, every `ui/*.md` (section 6 maps each page action to atoms).

**Size:** 366 atom rows = 363 static atoms + 3 dynamic atom families (`workflow.transition.<from>.<to>`, `field.<key>.view`, `field.<key>.edit`). Of the static atoms, 7 are baseline self-service atoms (`me.*`, always on) and 8 are instance-level atoms (not role-grantable). At runtime each field adds two atoms (`field.<key>.view`, `field.<key>.edit`) and each status pair a transition atom, but only restrictions are stored: open-by-default targets have no rows.

## Contents
1. Rules and resolution recap
2. The catalogue by resource group
3. Default grant matrix for the 12 built-in roles
4. Machine-readable seed (YAML)
5. UI matrix grouping (for `ui/admin-access.md`)
6. Traceability: every UI page action to atoms
7. DECISIONS-NEEDED

---

## 1. Rules and resolution recap

### 1.1 Vocabulary
| Term | Meaning |
|---|---|
| Atom | One named capability, `<resource>.<action>[.<qualifier>]`, lowercase, dots (conventions section 4). Fixed in code, listed here, stored in the `permission_atoms` registry. Admins cannot invent atoms. |
| Role | Named set of grants. A grant is `(atom, effect, scope, conditions)`. Roles are per workspace copies of the 12 built-in templates (section 3) and can be cloned and edited on plans with `custom_roles`. |
| Effect | `allow`, `deny`, or **inherit** (no row). In the matrix: Allow, Deny, Inherit/not set. |
| Assignment | A role granted to a user or group at a scope (workspace, team, project, customer; a time-boxed guest share is the one extra implicit scope, D-perm-4), optionally with expiry and an `access_level` clamp (`read`, `comment`, `full`, for guests). |
| Scope | Where a grant or assignment applies, section 1.3. |
| Condition | Small fixed predicate on a grant, section 1.4. |
| Member type | `internal`, `customer`, `guest`: hard ceiling, section 1.2. |
| Entitlement | Plan feature key checked server-side before any permission, section 1.7. |

### 1.2 Member-type ceilings (hard boundary, enforced in code)
- Every atom carries a `member types` set. Atoms whose set does not include `customer` or `guest` are **internal-only**. Examples: `comment.read.internal`, `comment.create.internal`, `attachment.read.internal`, `issue.history.read`, `customer.financial.read`, every admin atom.
- A role has a `member_type`. Customer roles can only hold atoms allowing `customer`; guest roles only atoms allowing `guest`; the role editor greys the cell and the API rejects the write with `422 validation_failed` (`code: member_type_ceiling`). The same check runs at `authz.Can` time, so a mis-migrated grant, an elevation, an OAuth app or an API key can never exceed the ceiling.
- A user's effective member type is that of the workspace membership, not of an individual role. An internal member holding the `Guest` role has no effect; a customer member can never be elevated into an internal role (elevation of customers is rejected).
- Customer and guest reads additionally pass the customer visibility predicate (ADR-008, R8.3): organisation or own-reported mode, per-customer filter, hide-from-customers label, `customer_visible` field config, `visibility = external` comments, customer-visible worklogs and attachments. Permissions say whether the action class is allowed; visibility predicates say which rows.

### 1.3 Scopes
Grants and assignments can be narrowed to a scope. A scope only applies where the atom lists it in the "scopes" column.
| Code | Scope type | Target | Matches a resource when |
|---|---|---|---|
| W | `workspace` | the workspace | always (default) |
| T | `team` | `team_id` (sub-teams inherit only if the team toggles inheritance) | resource belongs to the team |
| P | `project` | `project_id` | issue/doc/milestone belongs to the project |
| I | `issue_type` | `issue_type_id` | issue has that type |
| X | `transition` | `workflow_transition` target | expressed **inside the atom id** (`workflow.transition.<from>.<to>`), see 1.6 |
| F | `field` | `field key` | expressed **inside the atom id** (`field.<key>.view` and `.edit`), see 1.6 |
| C | `customer` | `customer_id` | resource belongs to or is requested by that customer org (or the actor is a member of it) |
| L | `label` | `label_id` | issue carries the label (used to hide or protect labelled issues, and for `label.assign` of one label) |
| N | `instance` | the installation | instance operator atoms only, not role-grantable (1.9) |
Scopes combine with AND when an assignment is scoped (a Developer assignment at team Platform plus a role override at issue type Bug applies only to Bug issues of team Platform). Matching walks the chain workspace, team, project, issue type, customer, label for the resource.

### 1.4 Conditions (fixed vocabulary, no code)
| Code | Name | True when | Pushed down to SQL as |
|---|---|---|---|
| o | `own_only` | actor is the creator or an assignee of the issue; for comments, worklogs, attachments, views, dashboards, rules, macros the author/owner; for exports the requester | `issues.created_by_id = $actor OR $actor = ANY(assignee_ids)`; `author_id = $actor` |
| c | `same_customer` | resource's customer equals the actor's customer org (or customer in the actor's visible set) | `issues.customer_id = $actor_customer` (plus visibility mode, filter, hide label) |
| k | `status_category_in` | issue status category is in the listed set (`triage, backlog, unstarted, started, completed, canceled`) | `status.category = ANY($cats)` |
A grant may carry several conditions (AND). A condition not listed for an atom is rejected at write time. A **false condition means the grant does not match** (for a Deny row it means the deny does not apply).

### 1.5 Resolution algorithm (`authz.Can(actor, atom, resource) -> allow|deny + reason`)
1. **Entitlement.** If the atom's plan key is not enabled for the workspace: deny with `entitlement_required` (`feature` key in the problem body). Instance atoms: actor must be in `instance_admins`.
2. **Ceiling.** If the actor's member type is not in the atom's member types: deny (`member_type_ceiling`).
3. **Baseline.** Atoms flagged baseline (`me.*`) are allowed for every authenticated active member; they are not in the role matrix.
4. **Collect grants.** All assignments of the actor that are active (not expired, not suspended), directly, through groups, and through active elevations, whose scope matches the resource; for each, the role's grant rows for the atom and its **candidate atoms** (1.6), whose scope and conditions match. An assignment `access_level` of `read` clamps every write atom to deny and `comment` additionally allows only the comment atoms (guests).
5. **Deny wins.** Any matching deny row (at any scope level) means deny. The reason names the role, assignment, scope and row. (D-perm-1 for the alternative.)
6. **Allow.** Any matching allow row means allow.
7. **Open-by-default families.** For `workflow.transition.<from>.<to>`, `field.<key>.view` and `field.<key>.edit`, internal members that hold the coarse atom (`issue.transition`, `issue.read`, `issue.update`) are allowed when no deny matched **and** the target is not *closed* (1.6). Customers and guests never get open-by-default; they need an explicit allow row (seeded on their roles).
8. **Otherwise deny** (`no_grant`). There is no implicit allow for any other atom.
9. **Field and gate postfix.** After an allow, field config is applied for customers (`customer_visible`, `customer_editable`) and transition gates run; they can only restrict further.
Every denied check of an atom with audit level `security` is audited, with the explain payload (`POST /v1/authz/explain` returns the same trace).

List endpoints do not call `Can` per row: the same grants are compiled into SQL predicates (scope chain, conditions, visibility) appended to the query (ADR-008 layer 5). `authz.Can` is used for single-resource and write checks. Bulk and batch endpoints check every item and return per-item results.

### 1.6 Dynamic atoms: syntax, storage, checking
| Family | Syntax | Key segment | Example |
|---|---|---|---|
| Transition | `workflow.transition.<from_status_id>.<to_status_id>` | status id (UUID) or `*` per side | `workflow.transition.0190a...c1.0190a...f7`, `workflow.transition.*.0190a...f7` (any into), `workflow.transition.*.*` |
| Field view | `field.<key>.view` | field `key` (lowercase slug `[a-z][a-z0-9_]{0,62}`, immutable) or `*` | `field.resolution_notes.view`, `field.*.view` |
| Field edit | `field.<key>.edit` | same | `field.environment.edit`, `field.*.edit` |
**Storage.** `permission_atoms` holds static atoms by exact id and the three families as pattern rows (`kind = 'pattern'`, regex, referent table). `role_permissions(role_id, atom text, effect, scope_type, scope_id, conditions jsonb, workspace_id)` stores the concrete atom text (e.g. `workflow.transition.<uuid>.<uuid>`). On write the service validates: regex matches a family; ids exist in the workspace (`statuses`, `custom_field_defs` or built-in field registry); atom plan key; ceiling; allowed scopes and conditions of the family row. When a status or field is deleted its grant rows get `orphaned_at` and are ignored; role publish validation lists orphans for cleanup. Built-in field keys are reserved (section 1.6.1).
**Checking.** Candidate atoms for a transition are, in order: `workflow.transition.<from>.<to>`, `workflow.transition.<from>.*`, `workflow.transition.*.<to>`, `workflow.transition.*.*`. For a field edit: `field.<key>.edit`, `field.*.edit`. Same for view. All candidates are looked up in one indexed query `(role_id, atom IN (...))`. Deny anywhere wins; allow anywhere allows.
**Closure (restrict-to).** A transition or field is *closed* when at least one allow row exists for an **exact or partially wildcarded** candidate (not for `*.*` / `field.*.*`) in the same scope chain, held by anyone. A closed transition then requires the actor to hold an allow on a matching candidate. This is how "only Support lead may edit `resolution_notes` on type Support Request" and "only QA may move In Review to Done" are expressed with one row, and how "Developers cannot move UAT to In Progress" is expressed with one deny row. The roles editor shows an "open" badge until a restriction exists, and shows the closing allow list. (D-perm-2.)
**Customers and reopen.** Customers never use transition atoms. `issue.reopen` moves a completed or canceled issue to the team's configured reopen status; gates still run.
**Rules, imports, integrations.** Actions executed by rules run as the rule's `run_as` actor and pass the same dynamic checks. Rule publish rejects a rule whose `run_as` cannot perform its actions (C19). Importer private path uses `import.bypass_gates`, not a transition atom.
#### 1.6.1 Built-in field keys (reserved, always present)
| Key | View/edit notes | Customer defaults in blueprints (config, not permission) |
|---|---|---|
| `title`, `description` | edit needs `issue.update` | visible, editable until triaged |
| `acceptance_criteria`, `resolution_notes` | internal fields | hidden (resolution notes may be shown after resolution) |
| `resolution` | value set at close | visible read-only |
| `priority`, `assignees`, `reporter`, `requester` | `assignees` shown to customers per team `show_assignee_to_customers` | priority visible, assignees per setting, editable never |
| `labels`, `components`, `milestone`, `cycle`, `parent`, `project` | classification and planning | hidden |
| `estimate`, `original_estimate`, `remaining_estimate`, `start_date`, `due_date` | time and planning; `time_spent` is computed (view only) | hidden; due date optional |
| `affects_versions`, `fix_versions`, `environment` | versions and environment | optional per type |
| `customer`, `customer_visible`, `sla_policy`, `origin` | `origin` is view only | hidden |
| Role fields and custom fields | `key` chosen by the admin, immutable | per field config |
Status, team and issue type are not fields for permission purposes: they use `issue.transition`, `issue.move_team`, `issue.type.change`.

### 1.7 Plan entitlements
Entitlement keys below are checked server-side (`entitlement_required`, 402/403). "Min plan" follows `16-editions-and-plans.md`; entries marked proposed are not in that file yet and are flagged for decision. Limits (counts, rates) live in `entitlements` rows, not in this catalogue.
| Key | Min plan | Source or note |
|---|---|---|
| `core` | Free | Issues, projects, cycles, boards, list, search, comments, labels, built-in roles (16) |
| `custom_fields` | Free | Free has a few; limits by plan (16, fields max 200) |
| `custom_roles` | Plus | Custom roles and permission editing (16) |
| `groups` | Plus | Groups can hold roles; proposed with custom roles |
| `guest_access` | Pro | Time-boxed guests; proposed |
| `rules` | Free | Rules, run limits per plan (16 rule limits) |
| `gates` | Free | Gates basic on Free (16) |
| `customers` | Pro | Customers basic (16) |
| `service_desk` | Pro | Service desk basic (16) |
| `sla` | Pro | SLAs basic (16) |
| `email_channel` | Pro | Email channel basic (16) |
| `canned` | Pro | Canned responses; part of service desk |
| `csat` | Plus | CSAT; proposed |
| `kb` | Pro | Knowledge base internal and customer; proposed |
| `kb_public` | Plus | KB public site (knowledge-docs.md: public site from Plus) |
| `translation` | Plus | Translation and glossary (16) |
| `time_tracking` | Pro | Time tracking (16) |
| `versions` | Pro | Versions, releases, components (16) |
| `roadmap` | Pro | Roadmap (16) |
| `projects_adv` | Pro | Project dependencies and templates; proposed |
| `documents` | Pro | Documents (16); collaborative editing from Pro with room limits |
| `dashboards` | Free | Dashboards basic on Free, advanced widget types gated by widget entitlement (16) |
| `scheduled_reports` | Plus | Scheduled reports (dashboards.md) |
| `bi_access` | Plus | BI read-only access (dashboards.md) |
| `share_links` | Pro | Token share links; proposed |
| `public_snapshot` | Enterprise | Public snapshot (views-search-home.md) |
| `integrations_git` | Free | 1 integration on Free, few on Pro, all on Plus (16) |
| `chat_integrations` | Free | Slack and Teams share the integration count limit (16) |
| `api` | Free | Limited rate on Free (16) |
| `webhooks` | Free | Limited on Free (16) |
| `oauth_apps` | Pro | Applications; proposed |
| `mcp` | Pro | MCP server; proposed |
| `ai` | Pro | AI token allowance (16) |
| `ai_agents` | Plus | Agents as assignees; proposed |
| `loops` | Enterprise | Loops (Phase 4); proposed |
| `audit_log` | Plus | Audit log basic from Plus (16) |
| `audit_siem` | Enterprise | SIEM stream (admin-data.md) |
| `retention` | Plus | Retention policies (16) |
| `export` | Plus | Export basic from Plus (16); see D-perm-9 |
| `export_full` | Enterprise | Full workspace export, long retention (16) |
| `import` | Free | Importers needed on every plan; proposed (J5 is P0) |
| `sync_connectors` | Plus | Sync connectors; proposed |
| `auth_realms` | Plus | OIDC realms Plus, SAML and customer realms Enterprise (16) |
| `scim` | Enterprise | SCIM (16) |
| `draft_publish` | Plus | Draft and publish config (16) |
| `config_as_code` | Plus | Config as code (16) |
| `blueprint_custom` | Pro | Custom blueprints; proposed |
| `blueprint_share` | Plus | Blueprint export and import (admin-workspace.md: sharing from Plus) |
| `access_tools` | Plus | View as, access requests, elevation; proposed |
| `access_reviews` | Enterprise | Periodic access reviews; proposed |
| `issue_types_custom` | Pro | Issue type customisation; basic on Free (16) |
| `workflow_custom` | Pro | Workflow editing and per-type workflows; basic on Free (16) |
| `terminology` | Pro | Terminology; basic on Free (16) |
| `custom_branding` | Pro | Branding; proposed |
| `custom_domain` | Plus | Custom domain; proposed |
| `search_attachments` | Pro | Attachment text search; proposed |
| `billing` | SaaS only | Hidden on self-hosted; licence file replaces it |
| `instance_admin` | Instance | Instance operators only, not a plan feature |

### 1.8 Audit levels
| Level | Meaning |
|---|---|
| `none` | Reads and low-risk personal actions; request log only. |
| `log` | Successful mutations write an `audit_log` row (actor, atom, target, before/after, request id). |
| `security` | Everything in `log`, plus **denied attempts** are logged, the event is eligible for the SIEM stream, and the row is flagged for the access review report. Used for permission, identity, exposure, destructive and cost-affecting actions. |
Event names for audit rows come from `catalogs/events.md` (`audit.<atom>` naming is not used; the event is the entity event, the atom is a column).

### 1.9 Baseline, instance and versioning rules
- **Baseline atoms** (the `me.*` atoms marked BASELINE): needed for the app shell and personal settings to load; not editable in the matrix and allowed for every active member of every type. `workspace.read` is a normal atom held by every built-in role. `me.layout.edit` is a normal internal-only atom.
- **Instance atoms** (`instance.*`, scope `instance`): not stored in role grants; granted through the `instance_admins` list in instance config (ADR-005). They never appear in workspace blueprints, imports or role JSON.
- **Atom registry versioning:** each atom has `since_version`; removals set `deprecated_at` and stay resolvable for two releases. A release that adds atoms ships a migration that seeds them into the **built-in** role templates and workspace copies that are still unmodified; modified and custom roles get nothing and the role editor shows "new permissions available". An atom never changes meaning.
- **Cache:** effective grants per (workspace, principal) cached under 60 s and invalidated by `role.published`, `assignment.changed`, `group.changed`, `elevation.changed` events.
- **API keys and OAuth:** token permissions are `creator permissions ∩ key scope` (`read` = all read atoms, `write` = plus non-admin writes, `admin` = plus admin atoms); app users hold a role and never more than the authorising user for on-behalf-of tokens. View-as tokens are read-only and carry `act_as`.

### 1.10 Requires (dependencies the role editor enforces as warnings)
Granting an atom without its prerequisite is allowed but flagged ("has no effect without ..."), except ceilings which are errors. The seed block in section 4 carries the same map under `requires`.
| Atom | Needs |
|---|---|
| `issue.create` | `issue.read` |
| `issue.update` | `issue.read` |
| `issue.delete` | `issue.read` |
| `issue.archive` | `issue.read` |
| `issue.restore` | `issue.read` |
| `issue.move_team` | `issue.update` |
| `issue.type.change` | `issue.update` |
| `issue.transition` | `issue.read` |
| `issue.reopen` | `issue.read` |
| `issue.assign.self` | `issue.read` |
| `issue.triage` | `issue.transition` |
| `issue.merge` | `issue.update` |
| `issue.bulk_update` | `issue.update` |
| `issue.relation.manage` | `issue.update` |
| `issue.checklist.manage` | `issue.update` |
| `issue.share.guest` | `issue.read` |
| `issue.visibility.customer.set` | `issue.update` |
| `issue.git_link.manage` | `issue.git_link.read` |
| `git.branch.create` | `issue.git_link.read` |
| `comment.create.external` | `comment.read.external` |
| `comment.create.internal` | `comment.read.internal` |
| `comment.edit` | `comment.read.external` |
| `comment.delete` | `comment.read.external` |
| `comment.visibility.change` | `comment.read.internal` |
| `comment.thread.resolve` | `comment.read.external` |
| `comment.inline.create` | `comment.read.internal` |
| `attachment.upload` | `attachment.read` |
| `attachment.visibility.set` | `attachment.read.internal` |
| `attachment.delete` | `attachment.read` |
| `worklog.create` | `worklog.read` |
| `worklog.edit` | `worklog.read` |
| `worklog.delete` | `worklog.read` |
| `worklog.visibility.set` | `worklog.read` |
| `workflow.edit` | `workflow.read` |
| `workflow.publish` | `workflow.edit` |
| `workflow.transitions.edit` | `workflow.edit` |
| `workflow.status.delete` | `workflow.edit` |
| `gate.manage` | `gate.read` |
| `gate.override` | `gate.read` |
| `field.config.edit` | `field.config.read` |
| `field.config.publish` | `field.config.edit` |
| `field.definition.manage` | `field.definition.read` |
| `field.convert` | `field.definition.manage` |
| `field.backfill` | `field.definition.manage` |
| `label.edit` | `label.read` |
| `label.delete` | `label.read` |
| `label.assign` | `label.read` |
| `component.manage` | `component.read` |
| `version.manage` | `version.read` |
| `project.edit` | `project.read` |
| `project.delete` | `project.read` |
| `milestone.manage` | `project.read` |
| `cycle.manage` | `cycle.read` |
| `cycle.complete` | `cycle.read` |
| `release.manage` | `release.read` |
| `release.notes.publish` | `release.read` |
| `roadmap.share.manage` | `roadmap.read` |
| `view.share` | `view.read` |
| `view.edit` | `view.read` |
| `dashboard.edit` | `dashboard.read` |
| `dashboard.share` | `dashboard.read` |
| `analytics.query` | `dashboard.read` |
| `doc.edit` | `doc.read` |
| `doc.comment` | `doc.read` |
| `kb.author` | `kb.read.internal` |
| `kb.publish` | `kb.read.internal` |
| `customer.edit` | `customer.read` |
| `customer.financial.read` | `customer.read` |
| `customer.merge` | `customer.read` |
| `customer_request.create` | `customer_request.read` |
| `servicedesk.queue.claim` | `servicedesk.read` |
| `sla.override` | `sla.read` |
| `sla.policy.manage` | `sla.read` |
| `macro.run` | `macro.read` |
| `canned.manage` | `canned.read` |
| `csat.manage` | `csat.read` |
| `rule.edit` | `rule.read` |
| `rule.publish` | `rule.edit` |
| `rule.test.live` | `rule.test` |
| `webhook.manage` | `webhook.read` |
| `webhook.internal.enable` | `webhook.manage` |
| `oauth_app.manage` | `oauth_app.read` |
| `sync.connector.manage` | `sync.connector.read` |
| `import.rollback` | `import.read` |
| `export.customer_data` | `export.view` |
| `audit.export` | `audit.read` |
| `retention.manage` | `retention.read` |
| `role.manage` | `role.read` |
| `role.publish` | `role.manage` |
| `role.override.manage` | `role.manage` |
| `group.manage` | `group.read` |
| `realm.manage` | `realm.read` |
| `security_policy.manage` | `security_policy.read` |
| `team.edit` | `team.read` |
| `team.settings.workflow.edit` | `team.settings.read` |
| `access.request.review` | `access.request.read` |
| `access_review.manage` | `access_review.read` |
| `blueprint.apply` | `blueprint.read` |
| `config.version.restore` | `config.version.read` |
| `translation.glossary.manage` | `translation.glossary.read` |
| `billing.manage` | `billing.read` |

---

## 2. The catalogue by resource group

Column legend. **Scopes:** workspace, team, project, issue_type, customer, label, instance (transition and field scopes are carried by the dynamic atom id, 1.6). **Conds:** `own_only`, `same_customer`, `status_category_in`. **Member types:** internal / customer / guest. **Plan:** entitlement key (section 1.7). **Audit:** none / log / security (1.8). **Guards:** API endpoints and UI actions the atom protects. Translations of names and descriptions live in i18n keys `perm.<atom>.name` and `perm.<atom>.desc`; the English description is the one below.

### 2.1 Issues (`issues`, 29 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `issue.read` | Read issues (list, board, detail, peek, quick look, counts, my issues) | workspace,team,project,issue_type,customer,label | own_only,same_customer,status_category_in | internal/customer/guest | `core` | none | GET /v1/issues, /v1/issues/{id}, POST /v1/issues/query, /v1/me/issues; list, peek, board |
| `issue.create` | Create issues, sub-issues, from template, URL, inline add, customer New ticket | workspace,team,project,issue_type | - | internal/customer/guest | `core` | log | POST /v1/issues; `C`, `Alt+C`, inline quick add, `/new` |
| `issue.update` | Edit issue properties (each field still checked by field.<key>.edit) | workspace,team,project,issue_type,customer,label | own_only,same_customer,status_category_in | internal/customer/guest | `core` | log | PATCH /v1/issues/{id}; inline pickers, table cells, drag |
| `issue.delete` | Delete issue (soft delete, restorable until purge) | workspace,team,project,issue_type | own_only,status_category_in | internal | `core` | log | DELETE /v1/issues/{id}; `Mod+Delete`, bulk delete |
| `issue.restore` | Restore archived or deleted issue, undo toast | workspace,team,project | - | internal | `core` | log | POST /v1/issues/{id}/restore; `Mod+Z` |
| `issue.archive` | Archive issue | workspace,team,project,issue_type | own_only,status_category_in | internal | `core` | log | POST /v1/issues/{id}/archive |
| `issue.purge` | Permanently delete before retention window | workspace | - | internal | `core` | security | DELETE /v1/issues/{id}?purge=true; trash view |
| `issue.move_team` | Move issue to another team (key changes, old key redirects) | workspace,team,project | - | internal | `core` | log | PATCH team_id; `Shift+M`; bulk move |
| `issue.type.change` | Change issue type (workflow mapping dialog) | workspace,team,project,issue_type | status_category_in | internal | `core` | log | PATCH issue_type_id; type icon in header |
| `issue.transition` | Change status at all; concrete moves also need workflow.transition.<from>.<to> | workspace,team,project,issue_type,customer,label | own_only,status_category_in | internal | `core` | log | PATCH status_id; board drag, `S`, bulk, macros |
| `issue.reopen` | Reopen a done or canceled issue (customer path, bypasses transition atoms, gates still run) | workspace,team,project,customer | same_customer,own_only,status_category_in | internal/customer | `core` | log | POST /v1/issues/{id}/reopen; Reopen button |
| `issue.assign.self` | Assign or claim for self even when field.assignees.edit is restricted | workspace,team,project | status_category_in | internal | `core` | log | `I`, claim next, hover action |
| `issue.triage` | Accept, decline, mark duplicate, snooze in Triage | workspace,team | - | internal | `core` | log | POST /v1/issues/{id}/triage/*; keys `1` `2` `3` `H` |
| `issue.merge` | Merge ticket into another ticket | workspace,team | - | internal | `service_desk` | log | POST /v1/issues/{id}/merge |
| `issue.bulk_update` | Use batch endpoint and bulk bar (each item re-checked, per-item results) | workspace,team | - | internal | `core` | log | POST /v1/issues/batch-update; bulk bar |
| `issue.relation.manage` | Add or remove relations (blocks, relates, duplicate), mark duplicate | workspace,team,project | - | internal | `core` | log | /v1/issues/{id}/relations; `/` menu |
| `issue.checklist.manage` | Checklist items, convert item to sub-issue | workspace,team,project | own_only | internal | `core` | log | /v1/issues/{id}/checklist; `Shift+O` |
| `issue.subscribe` | Subscribe or unsubscribe myself | workspace,team,project,issue_type,customer | same_customer | internal/customer/guest | `core` | none | POST /v1/issues/{id}/subscribers/me; `Shift+S` |
| `issue.subscriber.manage` | Add or remove other subscribers | workspace,team,project | - | internal | `core` | log | /v1/issues/{id}/subscribers; `Shift+W` |
| `issue.share.guest` | Share one issue with a guest (time-boxed share, see D-perm-4) | workspace,team,project,customer,label | - | internal | `guest_access` | security | POST /v1/issues/{id}/shares; Share button |
| `issue.visibility.customer.set` | Toggle visible-to-customer on an issue | workspace,team,customer | - | internal | `service_desk` | log | PATCH customer_visible; sidebar toggle |
| `issue.history.read` | History tab (issue_events with actor types) | workspace,team,project,issue_type | - | internal | `core` | none | GET /v1/issues/{id}/events |
| `issue.description_history.read` | Read description version history | workspace,team,project | - | internal | `core` | none | GET /v1/issues/{id}/description-versions |
| `issue.description_history.restore` | Restore an earlier description version | workspace,team,project | own_only | internal | `core` | log | POST .../description-versions/{v}/restore |
| `issue.git_link.read` | See branches, PRs, commits, CI state | workspace,team,project | - | internal | `integrations_git` | none | include=git_links; Git links section |
| `issue.git_link.manage` | Manual link or unlink of branch/PR/commit | workspace,team,project | - | internal | `integrations_git` | log | /v1/issues/{id}/git-links |
| `git.branch.create` | Create branch from issue through provider API | workspace,team,project | - | internal | `integrations_git` | log | POST /v1/issues/{id}/git/branches |
| `issue.template.read` | Use issue templates | workspace,team,issue_type | - | internal | `core` | none | GET /v1/templates; `Alt+C` |
| `issue.template.manage` | Create, edit, delete issue templates and bug templates | workspace,team,issue_type | - | internal | `core` | log | /v1/templates (write); Team Templates tab |

### 2.2 Comments (`comments`, 11 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `comment.read.external` | Read external (customer-visible) comments | workspace,team,project,issue_type,customer,label | same_customer,status_category_in | internal/customer/guest | `core` | none | GET /v1/issues/{id}/comments; customer view |
| `comment.read.internal` | Read internal notes (never to customer or guest) | workspace,team,project,issue_type,label | status_category_in | internal | `core` | none | same endpoint, internal rows; search, webhooks opt-in |
| `comment.create.external` | Post external comment (notifies the customer) | workspace,team,project,issue_type,customer | same_customer,status_category_in | internal/customer/guest | `core` | log | POST /v1/issues/{id}/comments visibility=external |
| `comment.create.internal` | Post internal note | workspace,team,project,issue_type | status_category_in | internal | `core` | log | POST comments visibility=internal |
| `comment.edit` | Edit a comment (shows edited, window from comment_settings) | workspace,team,project | own_only | internal/customer/guest | `core` | log | PATCH /v1/comments/{id} |
| `comment.delete` | Delete a comment | workspace,team,project | own_only | internal/customer/guest | `core` | log | DELETE /v1/comments/{id} |
| `comment.visibility.change` | Change visibility after posting (external to internal blocked once customer saw it unless audited override) | workspace,team,project | own_only | internal | `core` | security | PATCH /v1/comments/{id} visibility |
| `comment.react` | React to issues and readable comments | workspace,team,project | - | internal/customer/guest | `core` | none | POST /v1/reactions |
| `comment.thread.resolve` | Resolve or reopen a thread | workspace,team,project | own_only | internal | `core` | log | POST /v1/comments/{id}/resolve |
| `comment.inline.create` | Inline comment anchored to description text | workspace,team,project | status_category_in | internal | `core` | log | POST comments anchor=...; `Shift+Q` |
| `comment.settings.manage` | Enable or disable comment features and default visibility per workspace or team | workspace,team | - | internal | `core` | log | PATCH comment_settings |

### 2.3 Attachments (`attachments`, 6 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `attachment.read` | Read or download attachments the actor may see (customer-visible only for customer types) | workspace,team,project,issue_type,customer,label | same_customer,status_category_in | internal/customer/guest | `core` | none | GET /v1/files/{id}; attachments grid |
| `attachment.read.internal` | Read internal-only attachments | workspace,team,project,issue_type | status_category_in | internal | `core` | none | same endpoint, internal rows |
| `attachment.upload` | Upload and attach files (presign, complete, paste, camera) | workspace,team,project,issue_type,customer | same_customer,status_category_in | internal/customer/guest | `core` | log | POST /v1/files/presign, /complete; `Shift+A` |
| `attachment.visibility.set` | Mark attachment internal or customer-visible | workspace,team,project,issue_type | own_only | internal | `service_desk` | log | PATCH /v1/attachments/{id} |
| `attachment.delete` | Delete attachment | workspace,team,project | own_only | internal/customer/guest | `core` | log | DELETE /v1/attachments/{id} |
| `attachment.limit.manage` | Set workspace upload limit (up to 25 MB) and scanner policy | workspace | - | internal | `core` | log | PUT /v1/workspace/security-policy (limits) |

### 2.4 Worklogs and time (`worklogs`, 6 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `worklog.read` | Read worklogs (internal view) | workspace,team,project,issue_type | - | internal | `time_tracking` | none | GET /v1/issues/{id}/worklogs; Worklog tab |
| `worklog.read.customer` | Read customer-visible worklogs | workspace,team,project,issue_type,customer | same_customer | internal/customer/guest | `time_tracking` | none | worklogs in customer view |
| `worklog.create` | Log time | workspace,team,project,issue_type | own_only,status_category_in | internal | `time_tracking` | log | POST /v1/issues/{id}/worklogs; `W` |
| `worklog.edit` | Edit a worklog | workspace,team,project | own_only | internal | `time_tracking` | log | PATCH /v1/worklogs/{id} |
| `worklog.delete` | Delete a worklog | workspace,team,project | own_only | internal | `time_tracking` | log | DELETE /v1/worklogs/{id} |
| `worklog.visibility.set` | Mark worklog customer-visible | workspace,team,project,issue_type | own_only | internal | `time_tracking` | log | PATCH worklog customer_visible |

### 2.5 Workflow, transitions, issue types, gates (`workflow`, 13 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `workflow.read` | Read workflows, statuses and the allowed moves for the actor | workspace,team,issue_type | - | internal/customer/guest | `core` | none | GET /v1/workflows, /v1/teams/{id}/transitions |
| `workflow.edit` | Edit workflow draft (statuses, categories, colours, SLA pause, defaults, WIP limits) | workspace,team,issue_type | - | internal | `workflow_custom` | log | PATCH /v1/workflows/{id} |
| `workflow.publish` | Publish a workflow draft as a version | workspace,team | - | internal | `draft_publish` | security | POST /v1/workflows/{id}/publish |
| `workflow.transitions.edit` | Edit transition matrix, per-transition roles, required comment (strict mode) | workspace,team,issue_type | - | internal | `workflow_custom` | log | PATCH /v1/workflows/{id} transitions |
| `workflow.status.delete` | Delete or archive a status with a replacement per category (batch job) | workspace,team | - | internal | `workflow_custom` | security | POST /v1/statuses/{id}/delete-plan, DELETE |
| `workflow.status.visibility.manage` | Hide statuses per team, role or group | workspace,team | - | internal | `workflow_custom` | log | PUT /v1/statuses/{id}/visibility |
| `workflow.transition.<from>.<to>` | DYNAMIC. Perform one specific status move; from and to are status ids or `*`. Default open for internal members who hold issue.transition, see section 1.6 | workspace,team,project,issue_type | own_only,status_category_in | internal | `core` | log | PATCH status_id, board drag, bulk, macros, rules with run_as |
| `issue_type.read` | List issue types | workspace | - | internal/customer/guest | `core` | none | GET /v1/issue-types; pickers |
| `issue_type.manage` | Create, edit, archive issue types and hierarchy rules | workspace | - | internal | `issue_types_custom` | log | POST/PATCH /v1/issue-types |
| `issue_type.enable` | Enable issue types per team and map workflows | workspace,team | - | internal | `issue_types_custom` | log | PUT /v1/teams/{id}/issue-types |
| `gate.read` | Read gate definitions and messages on transitions | workspace,team,issue_type | - | internal | `gates` | none | GET /v1/workflows gates |
| `gate.manage` | Create or edit gates (required_fields, role_in, pr_merged, later types) | workspace,team,issue_type | - | internal | `gates` | log | PATCH /v1/workflows/{id} gates |
| `gate.override` | Override a failing gate with a reason or approve an approval gate | workspace,team,project | - | internal | `gates` | security | POST /v1/issues/{id}/gate-override |

### 2.6 Fields (`fields`, 12 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `field.config.read` | Resolve effective field configuration for the actor | workspace,team,issue_type | - | internal/customer/guest | `core` | none | GET /v1/teams/{id}/create-config, /v1/issues/{id}/field-config |
| `field.definition.read` | Read the field catalogue | workspace,issue_type | - | internal | `core` | none | GET /v1/fields |
| `field.definition.manage` | Create, edit, archive custom fields and options | workspace | - | internal | `custom_fields` | log | POST/PATCH /v1/fields, archive |
| `field.convert` | Convert field type (preview and conversion job) | workspace | - | internal | `custom_fields` | security | POST /v1/fields/{id}/convert |
| `field.backfill` | Backfill or exempt values when making a field required | workspace,team | - | internal | `custom_fields` | log | POST /v1/fields/{id}/backfill |
| `field.usage.read` | Field usage report | workspace | - | internal | `custom_fields` | none | GET /v1/fields/{id}/usage |
| `field.config.edit` | Edit field configuration matrix draft (visible, required, customer flags, defaults, position) | workspace,team,issue_type | - | internal | `custom_fields` | log | PUT /v1/field-configs |
| `field.config.publish` | Publish field configuration draft | workspace | - | internal | `draft_publish` | security | POST /v1/field-configs/publish |
| `role_field.manage` | Define role fields (Developer, Developer lead, Product lead) | workspace | - | internal | `custom_fields` | log | POST /v1/fields kind=role |
| `role_field.defaults.manage` | Team and project defaults for role fields | team,project | - | internal | `core` | log | PATCH team/project role defaults |
| `field.<key>.view` | DYNAMIC. See one field value; `*` means all fields. Customer and guest also need field config customer_visible | workspace,team,project,issue_type,customer | same_customer | internal/customer/guest | `core` | none | every issue read, export, search, webhook payload |
| `field.<key>.edit` | DYNAMIC. Change one field; also needs issue.update (or issue.create on create). Customer also needs customer_editable | workspace,team,project,issue_type,customer | own_only,same_customer,status_category_in | internal/customer/guest | `core` | log | PATCH /v1/issues/{id}, create, bulk, import |

### 2.7 Labels, components, releases (`classification`, 11 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `label.read` | List and filter by labels | workspace,team | - | internal | `core` | none | GET /v1/labels |
| `label.create` | Create labels (also inline in picker) | workspace,team | - | internal | `core` | log | POST /v1/labels |
| `label.edit` | Rename, recolour, group labels | workspace,team | - | internal | `core` | log | PATCH /v1/labels/{id} |
| `label.delete` | Delete or merge labels | workspace,team | - | internal | `core` | log | DELETE /v1/labels/{id} |
| `label.assign` | Apply or remove a label; scope label restricts specific labels such as the hide-from-customers label | workspace,team,project,label | - | internal | `core` | log | PATCH issue labels; `L` |
| `label.system.manage` | Configure Migrated label and hide-from-customers label | workspace | - | internal | `core` | security | PUT /v1/workspace/settings labels |
| `component.read` | List components | workspace,team,project | - | internal | `versions` | none | GET /v1/components |
| `component.manage` | Create, edit, archive components and default assignees | workspace,team,project | - | internal | `versions` | log | /v1/components |
| `version.read` | List versions and releases of versions | workspace,team,project | - | internal/customer | `versions` | none | GET /v1/versions |
| `version.manage` | Create, edit, archive versions | workspace,team,project | - | internal | `versions` | log | /v1/versions |
| `environment.manage` | Manage environment field options | workspace,team,issue_type | - | internal | `versions` | log | PATCH environment options |

### 2.8 Projects, milestones, cycles, releases, roadmap (`planning`, 22 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `project.read` | Read projects | workspace,team,project | - | internal/guest | `core` | none | GET /v1/projects |
| `project.create` | Create projects | workspace,team | - | internal | `core` | log | POST /v1/projects |
| `project.edit` | Edit project, status, health, priority, dates (roadmap drag) | workspace,team,project | own_only | internal | `core` | log | PATCH /v1/projects/{id} |
| `project.delete` | Delete project | workspace,team,project | - | internal | `core` | log | DELETE /v1/projects/{id} |
| `project.archive` | Archive project | workspace,team,project | - | internal | `core` | log | POST /v1/projects/{id}/archive |
| `project.member.manage` | Project members and lead | workspace,team,project | - | internal | `core` | log | /v1/projects/{id}/members |
| `project.update.post` | Post project update with health | workspace,team,project | own_only | internal | `core` | log | POST /v1/projects/{id}/updates |
| `project.dependency.manage` | Project dependencies | workspace,team,project | - | internal | `projects_adv` | log | /v1/projects/{id}/dependencies |
| `project.resource.manage` | Links and files on a project | workspace,team,project | own_only | internal | `core` | log | /v1/projects/{id}/resources |
| `project.template.manage` | Project templates and reminder rule | workspace,team | - | internal | `projects_adv` | log | /v1/project-templates |
| `milestone.manage` | Create, edit, delete milestones | workspace,team,project | own_only | internal | `core` | log | /v1/projects/{id}/milestones |
| `cycle.read` | Read cycles and charts | team | - | internal | `core` | none | GET /v1/cycles |
| `cycle.manage` | Create, edit, delete cycles | team | - | internal | `core` | log | /v1/cycles |
| `cycle.complete` | Complete cycle, rollover, undo within 24 h | team | - | internal | `core` | log | POST /v1/cycles/{id}/complete |
| `cycle.capacity.edit` | Edit member capacity | team | own_only | internal | `core` | log | PUT member_capacity |
| `cycle.review.edit` | Edit cycle review notes | team | - | internal | `core` | log | PATCH /v1/cycles/{id}/review |
| `release.read` | Read releases, notes | workspace,team,project | - | internal/guest | `versions` | none | GET /v1/releases |
| `release.manage` | Create, edit, change release state | workspace,team,project | - | internal | `versions` | log | /v1/releases |
| `release.notes.publish` | Publish release notes page, post to chat or email customers | workspace,team,project | - | internal | `versions` | security | POST /v1/releases/{id}/notes/publish |
| `roadmap.read` | Roadmap timeline | workspace,team,project | - | internal/guest | `roadmap` | none | GET /v1/roadmap |
| `roadmap.share.manage` | Create, revoke roadmap share links | workspace | - | internal | `roadmap` | security | /v1/roadmap/shares |
| `roadmap.export` | Export roadmap PNG or CSV | workspace | - | internal | `roadmap` | log | GET /v1/roadmap/export |

### 2.9 Views, dashboards, documents, knowledge base (`content`, 37 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `view.read` | Open saved views and shared views | workspace,team,project,customer | same_customer | internal/customer/guest | `core` | none | GET /v1/views |
| `view.create` | Create personal views, save filter `Alt+V` | workspace | - | internal | `core` | none | POST /v1/views |
| `view.share` | Share view with people, groups, roles, teams, workspace | workspace,team | own_only | internal | `core` | log | POST /v1/views/{id}/share |
| `view.share.customer` | Make a view visible to a customer org | workspace,team,customer | - | internal | `service_desk` | security | POST /v1/views/{id}/share customer |
| `view.edit` | Edit a shared view | workspace,team | own_only | internal | `core` | log | PATCH /v1/views/{id} |
| `view.delete` | Delete a view | workspace,team | own_only | internal | `core` | log | DELETE /v1/views/{id} |
| `view.version.restore` | Restore earlier view version | workspace,team | own_only | internal | `core` | log | POST /v1/views/{id}/versions/{v}/restore |
| `view.share_link.manage` | Token share links for views | workspace,team,customer | own_only | internal | `share_links` | security | /v1/views/{id}/share links |
| `view.public_snapshot` | Public snapshot hiding internal fields | workspace | - | internal | `public_snapshot` | security | POST /v1/views/{id}/share public=true |
| `view.pin` | Pin view as team tab or sidebar item for others | workspace,team | - | internal | `core` | log | PATCH /v1/views/{id}/pin |
| `view.subscribe` | Subscribe to a view | workspace,team | - | internal | `core` | none | POST /v1/views/{id}/subscribe |
| `dashboard.read` | Open dashboards, TV mode | workspace,team,customer | - | internal/guest | `dashboards` | none | GET /v1/dashboards |
| `dashboard.create` | Create dashboards | workspace | - | internal | `dashboards` | log | POST /v1/dashboards |
| `dashboard.edit` | Edit dashboard and widgets | workspace,team | own_only | internal | `dashboards` | log | PATCH /v1/dashboards/{id}, widgets |
| `dashboard.delete` | Delete dashboard | workspace,team | own_only | internal | `dashboards` | log | DELETE /v1/dashboards/{id} |
| `dashboard.share` | Share to users, groups, roles, teams | workspace,team | own_only | internal | `dashboards` | log | POST /v1/dashboards/{id}/share |
| `dashboard.share_link.manage` | Token share links and TV wall tokens | workspace | own_only | internal | `dashboards` | security | /v1/dashboards/{id}/share links |
| `dashboard.schedule.manage` | Scheduled email or Slack snapshots | workspace | own_only | internal | `scheduled_reports` | log | /v1/dashboards/{id}/schedules |
| `analytics.query` | Run analytics queries for widgets and insights | workspace,team,project,customer | same_customer | internal | `dashboards` | none | POST /v1/analytics/query |
| `bi.access.manage` | BI read-only database role and reporting schema credentials | workspace | - | internal | `bi_access` | security | /v1/bi/credentials |
| `doc.read` | Read documents | workspace,team,project | - | internal/guest | `documents` | none | GET /v1/documents |
| `doc.create` | Create documents and folders | workspace,team,project | - | internal | `documents` | log | POST /v1/documents |
| `doc.edit` | Edit documents, collaborative editing | workspace,team,project | - | internal | `documents` | log | PATCH /v1/documents/{id}; wss collab |
| `doc.delete` | Delete document | workspace,team,project | own_only | internal | `documents` | log | DELETE /v1/documents/{id} |
| `doc.comment` | Comment and inline comment on documents | workspace,team,project | - | internal | `documents` | log | /v1/documents/{id}/comments |
| `doc.history.restore` | Restore document version | workspace,team,project | - | internal | `documents` | log | POST .../versions/{v}/restore |
| `doc.template.manage` | Document templates | workspace,team | - | internal | `documents` | log | /v1/doc-templates |
| `kb.read` | Read published KB articles for the actor audience | workspace,customer | same_customer | internal/customer/guest | `kb` | none | GET /v1/kb/articles, /v1/kb/search |
| `kb.read.internal` | Read internal KB articles and runbooks | workspace | - | internal | `kb` | none | GET /v1/kb/articles audience=internal |
| `kb.author` | Write and edit article drafts | workspace | own_only | internal | `kb` | log | POST/PATCH /v1/kb/articles |
| `kb.review` | Review step before publishing | workspace | - | internal | `kb` | log | POST /v1/kb/articles/{id}/review |
| `kb.publish` | Publish, unpublish, schedule | workspace | - | internal | `kb` | log | POST /v1/kb/articles/{id}/publish |
| `kb.delete` | Delete article | workspace | - | internal | `kb` | log | DELETE /v1/kb/articles/{id} |
| `kb.category.manage` | Categories, sections, audiences | workspace | - | internal | `kb` | log | /v1/kb/categories |
| `kb.feedback.create` | Helpful or not helpful, deflection signal | workspace | - | internal/customer/guest | `kb` | none | POST /v1/kb/feedback |
| `kb.feedback.read` | Feedback, view counts, no-result search log | workspace | - | internal | `kb` | none | GET /v1/kb/feedback, /v1/kb/search-log |
| `kb.public_site.manage` | Public site settings, domain, SEO | workspace | - | internal | `kb_public` | security | PUT /v1/kb/public-site |

### 2.10 Customers, requests, queue, SLA, macros, canned, CSAT (`servicedesk`, 40 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `customer.read` | Read customers, badges, customer context panel | workspace,team,customer | - | internal | `customers` | none | GET /v1/customers; /customers |
| `customer.org.read` | Customer member reads own organisation page | customer | same_customer | customer | `customers` | none | GET /v1/customers/{own}; customer layout |
| `customer.create` | Create customer | workspace | - | internal | `customers` | log | POST /v1/customers |
| `customer.edit` | Edit customer properties, tier, owner | workspace,customer | - | internal | `customers` | log | PATCH /v1/customers/{id} |
| `customer.delete` | Archive or delete customer | workspace,customer | - | internal | `customers` | security | DELETE /v1/customers/{id} |
| `customer.merge` | Merge duplicate customers (reversible 7 days) | workspace,customer | - | internal | `customers` | security | POST /v1/customers/{id}/merge |
| `customer.financial.read` | See revenue, ARR, contract values | workspace,customer | - | internal | `customers` | log | GET /v1/customers include=financial |
| `customer.financial.edit` | Edit revenue and contract values | workspace,customer | - | internal | `customers` | log | PATCH /v1/customers/{id} financial |
| `customer.contact.manage` | Staff manage contacts, invite customer admins and users | workspace,customer | - | internal | `customers` | log | /v1/customers/{id}/contacts |
| `customer.note.manage` | Internal customer notes | workspace,customer | own_only | internal | `customers` | log | /v1/customers/{id}/notes |
| `customer.visibility.manage` | Visibility mode, per-customer filter, hide label, assignee display | workspace,team,customer | - | internal | `customers` | security | PATCH /v1/customers/{id}/settings |
| `customer.tier.manage` | Tiers and contract definitions | workspace | - | internal | `customers` | log | /v1/customer-tiers |
| `customer.health.manage` | Health score weights | workspace | - | internal | `customers` | log | PUT /v1/customers/health-config |
| `customer.domain.manage` | Domains and auto-join rules | workspace,customer | - | internal | `customers` | security | PUT /v1/customers/{id}/domains |
| `customer.import` | Customer CSV import and CRM connector setup | workspace | - | internal | `customers` | log | POST /v1/customers/import |
| `customer.org.member.manage` | Invite, remove, change users inside own customer org (customer admin, limits from security policy) | customer | same_customer | internal/customer | `customers` | security | POST /v1/invitations scope=customer; /v1/customers/{own}/contacts |
| `customer_request.read` | Read customer requests and demand counts | workspace,team,customer | - | internal | `customers` | none | GET /v1/customer-requests |
| `customer_request.create` | Capture customer request or feedback | workspace,team,customer | - | internal | `customers` | log | POST /v1/customer-requests |
| `customer_request.edit` | Edit customer request | workspace,team,customer | own_only | internal | `customers` | log | PATCH /v1/customer-requests/{id} |
| `customer_request.delete` | Delete customer request | workspace,team,customer | - | internal | `customers` | log | DELETE /v1/customer-requests/{id} |
| `customer_request.link` | Link request to issues | workspace,team,customer | - | internal | `customers` | log | POST /v1/customer-requests/{id}/issues |
| `servicedesk.read` | Support queue tab and queue views | workspace,team | - | internal | `service_desk` | none | GET /v1/tickets/queue |
| `servicedesk.queue.claim` | Claim next and assign to me from queue | workspace,team | - | internal | `service_desk` | log | POST /v1/tickets/queue/claim |
| `servicedesk.queue.manage` | Queue views, defaults, round robin | workspace,team | - | internal | `service_desk` | log | PUT /v1/tickets/queue/config |
| `servicedesk.presence` | Send and read presence heartbeats, collision warning | workspace,team | - | internal | `service_desk` | none | POST /v1/presence |
| `sla.read` | See SLA timers, columns, policy of a ticket | workspace,team,issue_type | - | internal | `sla` | none | include=sla; list column |
| `sla.policy.manage` | Create, edit policies, targets, applicability | workspace,team,issue_type | - | internal | `sla` | log | /v1/sla/policies |
| `sla.calendar.manage` | Business-hours calendars and holidays | workspace,team,customer | - | internal | `sla` | log | /v1/sla/calendars |
| `sla.escalation.manage` | Escalation steps | workspace,team | - | internal | `sla` | log | /v1/sla/policies/{id}/escalations |
| `sla.override` | Extend, stop or reset a ticket SLA with reason | workspace,team,customer | - | internal | `sla` | security | POST /v1/issues/{id}/sla/override |
| `sla.recalculate` | Recalculate open tickets after policy change | workspace,team | - | internal | `sla` | security | POST /v1/sla/policies/{id}/recalculate |
| `sla.report.read` | SLA compliance reports | workspace,team | - | internal | `sla` | none | GET /v1/sla/reports |
| `macro.read` | List macros | workspace,team | - | internal | `service_desk` | none | GET /v1/macros |
| `macro.run` | Run macro on a ticket | workspace,team | - | internal | `service_desk` | log | POST /v1/issues/{id}/macros/{id}/run |
| `macro.manage` | Create and edit macros; own only means personal macros | workspace,team | own_only | internal | `service_desk` | log | /v1/macros |
| `canned.read` | Insert canned responses | workspace,team | - | internal | `canned` | none | GET /v1/canned-responses; `Mod+Shift+Space` then `R` |
| `canned.manage` | Create and edit canned responses; own only means personal | workspace,team | own_only | internal | `canned` | log | /v1/canned-responses |
| `csat.read` | CSAT results | workspace,team | own_only | internal | `csat` | none | GET /v1/csat/results |
| `csat.manage` | Enable CSAT, templates, delay | workspace,team | - | internal | `csat` | log | PUT /v1/csat/config |
| `csat.respond` | Answer a CSAT survey | workspace,customer | same_customer | customer | `csat` | log | POST /v1/csat/responses |

### 2.11 Notifications and personal baseline (`notifications`, 11 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `notification.defaults.manage` | Workspace and team notification defaults | workspace,team | - | internal | `core` | log | PATCH /v1/workspace/notification-defaults |
| `notification.override.user` | Override a user preferences (stored set_by_admin) | workspace | - | internal | `core` | log | PATCH /v1/admin/users/{id}/notification-prefs |
| `notification.lock.manage` | Lock notification types as mandatory | workspace | - | internal | `core` | log | PUT /v1/workspace/notification-locks |
| `me.profile.edit` | Edit own profile, avatar, role titles (BASELINE) | workspace | - | internal/customer/guest | `core` | none | PATCH /v1/me |
| `me.prefs.edit` | Edit own preferences and translation settings (BASELINE) | workspace | - | internal/customer/guest | `core` | none | PATCH /v1/me/prefs |
| `me.notifications.manage` | Read, snooze, archive own notifications and prefs, push devices (BASELINE) | workspace | - | internal/customer/guest | `core` | none | /v1/notifications, /v1/me/notification-prefs |
| `me.favorites.manage` | Favorites, recents, reminders (BASELINE) | workspace | - | internal/customer/guest | `core` | none | /v1/me/favorites |
| `me.drafts.manage` | Issue drafts and offline queue (BASELINE) | workspace | - | internal/customer/guest | `core` | none | PUT /v1/drafts/{id}; /v1/sync |
| `me.sessions.manage` | See and revoke own sessions (BASELINE) | workspace | - | internal/customer/guest | `core` | log | /v1/me/sessions |
| `me.permissions.read` | Read own permissions, navigation, entitlements, explain own 403 (BASELINE) | workspace | - | internal/customer/guest | `core` | none | GET /v1/me/permissions, /v1/me/navigation, POST /v1/authz/explain (self) |
| `me.layout.edit` | Customise own sidebar layout within admin locks | workspace | - | internal | `core` | none | PATCH /v1/me/prefs shell_layout |

### 2.12 Rules and automation (`automation`, 17 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `rule.read` | List and read rules | workspace,team,project,issue_type | - | internal | `rules` | none | GET /v1/rules |
| `rule.create` | Create rules | workspace,team,project,issue_type | - | internal | `rules` | log | POST /v1/rules |
| `rule.edit` | Edit rule draft (owner only when conditional) | workspace,team,project,issue_type | own_only | internal | `rules` | log | PATCH /v1/rules/{id} |
| `rule.delete` | Delete rule | workspace,team,project,issue_type | own_only | internal | `rules` | log | DELETE /v1/rules/{id} |
| `rule.publish` | Publish rule version | workspace,team,project,issue_type | own_only | internal | `rules` | log | POST /v1/rules/{id}/publish |
| `rule.enable` | Enable or disable rule | workspace,team,project,issue_type | own_only | internal | `rules` | log | POST /v1/rules/{id}/enable, /disable |
| `rule.test` | Dry-run test | workspace,team,project,issue_type | own_only | internal | `rules` | none | POST /v1/rules/{id}/test |
| `rule.test.live` | Run once for real after confirmation | workspace,team,project,issue_type | own_only | internal | `rules` | security | POST /v1/rules/{id}/test live=true |
| `rule.run.read` | Run history and why-did-it-run explainer | workspace,team,project,issue_type | - | internal | `rules` | none | GET /v1/rules/{id}/runs, /v1/rule-runs/{id} |
| `rule.usage.read` | Monthly run usage meter and limits | workspace | - | internal | `rules` | none | GET /v1/rules/usage |
| `rule.template.use` | Use rule templates, import and export JSON | workspace | - | internal | `rules` | log | GET /v1/rule-templates |
| `rule.order.manage` | Ordering, stop-processing flag, overlap checker | workspace,team | - | internal | `rules` | log | PUT /v1/rules/order |
| `rule.runas.system` | Set run-as to system | workspace | - | internal | `rules` | security | PATCH rule run_as=system |
| `rule.runas.restricted` | Set run-as to owner, restricted role or allowed groups | workspace,team | - | internal | `rules` | security | PATCH rule run_as, allowed_groups |
| `rule.limit.raise` | Raise actions-per-rule or rules-per-workspace above defaults (cost warning) | workspace | - | internal | `rules` | security | PUT /v1/workspace/rule-limits |
| `rule.webhook_in.manage` | Incoming webhook endpoint per rule, secret, mapping, IP allow-list | workspace | - | internal | `rules` | security | /v1/rules/{id}/incoming-webhook |
| `channel_route.manage` | Channel routing (post to Slack or Teams when text matches) | workspace,team,project | - | internal | `chat_integrations` | log | /v1/channel-routes |

### 2.13 Integrations, webhooks, API keys, OAuth, MCP, email (`integrations`, 29 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `integration.read` | Integrations overview and status | workspace,team | - | internal | `core` | none | GET /v1/integrations |
| `integration.git.manage` | Connect GitLab, GitHub, Bitbucket, repos, webhook secrets | workspace,team | - | internal | `integrations_git` | security | POST /v1/integrations/git/connect |
| `integration.slack.manage` | Connect Slack, channels, intake | workspace,team | - | internal | `chat_integrations` | security | POST /v1/integrations/slack/connect |
| `integration.teams.manage` | Connect Microsoft Teams | workspace,team | - | internal | `chat_integrations` | security | POST /v1/integrations/teams/connect |
| `integration.email.manage` | Outbound provider, inbound IMAP or SES, test | workspace | - | internal | `email_channel` | security | POST /v1/integrations/email/connect |
| `integration.credentials.rotate` | Rotate or disconnect integration credentials | workspace | - | internal | `core` | security | POST /v1/integrations/{id}/rotate, DELETE |
| `integration.account.link` | Link my own Slack or Git account | workspace | - | internal | `core` | log | POST /v1/me/connected-accounts |
| `email.address.manage` | Support addresses mapped to team, type, template | workspace,team | - | internal | `email_channel` | log | /v1/email/addresses |
| `email.domain.verify` | Custom sender domain, SPF, DKIM, DMARC | workspace | - | internal | `email_channel` | security | POST /v1/email/domains/verify |
| `email.template.manage` | Email templates per event and language | workspace,team | - | internal | `email_channel` | log | /v1/email/templates |
| `email.suppression.manage` | Bounce and complaint suppression list | workspace | - | internal | `email_channel` | log | /v1/email/suppressions |
| `webhook.read` | List webhooks and delivery log | workspace,team | - | internal | `webhooks` | none | GET /v1/webhooks, /deliveries |
| `webhook.manage` | Create, edit, disable, test webhooks | workspace,team | - | internal | `webhooks` | log | /v1/webhooks |
| `webhook.secret.rotate` | Reveal once or rotate signing secret | workspace,team | - | internal | `webhooks` | security | POST /v1/webhooks/{id}/rotate |
| `webhook.redeliver` | Redeliver a delivery | workspace,team | - | internal | `webhooks` | log | POST /v1/webhooks/{id}/redeliver |
| `webhook.internal.enable` | Include internal comments and customer-hidden fields in payloads | workspace,team | - | internal | `webhooks` | security | PATCH /v1/webhooks/{id} include_internal |
| `apikey.personal.manage` | Create, rotate, revoke my own API keys (policy limits scopes and expiry) | workspace | - | internal | `api` | log | /v1/api-keys scope=personal |
| `apikey.workspace.manage` | Workspace-scoped keys owned by app users | workspace | - | internal | `api` | security | /v1/api-keys scope=workspace |
| `apikey.read.all` | List other users keys (never secrets) | workspace | - | internal | `api` | log | GET /v1/api-keys?all=true |
| `apikey.revoke.any` | Revoke any key | workspace | - | internal | `api` | security | DELETE /v1/api-keys/{id} |
| `oauth_app.read` | List OAuth applications and grants | workspace | - | internal | `oauth_apps` | none | GET /v1/oauth-apps |
| `oauth_app.manage` | Create, edit OAuth applications, secrets, actor authorization | workspace | - | internal | `oauth_apps` | security | /v1/oauth-apps |
| `oauth_app.approve` | Approve third-party apps for users | workspace | - | internal | `oauth_apps` | security | POST /v1/oauth-apps/{id}/approve |
| `oauth_grant.revoke` | Revoke any OAuth grant | workspace | - | internal | `oauth_apps` | security | DELETE /v1/oauth-grants/{id} |
| `oauth.authorize` | Authorize an approved app for myself | workspace | - | internal | `oauth_apps` | log | GET /v1/oauth/authorize |
| `mcp.use` | Use the MCP server (tools run with the actor permissions) | workspace | - | internal | `mcp` | log | MCP endpoint |
| `mcp.manage` | Enable MCP, tool allow-list, tokens, usage log | workspace | - | internal | `mcp` | security | GET/PATCH /v1/mcp |
| `api.usage.read` | API rate-limit and cost usage panel | workspace | - | internal | `api` | none | GET /v1/api/usage |
| `api.explorer.use` | OpenAPI explorer (behind login) | workspace | - | internal | `api` | none | /explorer |

### 2.14 Import, sync, export, audit, retention (`data`, 21 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `import.create` | Create, dry-run, run, pause, re-run imports (wizard and CLI) | workspace,team | - | internal | `import` | security | POST /v1/imports |
| `import.read` | Import job history and logs | workspace | - | internal | `import` | none | GET /v1/imports |
| `import.rollback` | Roll back an import | workspace | - | internal | `import` | security | POST /v1/imports/{id}/rollback |
| `import.bypass_gates` | Use private fast path with bypass_gates | workspace | - | internal | `import` | security | POST /v1/imports path=private |
| `sync.connector.read` | View connectors and health | workspace | - | internal | `sync_connectors` | none | GET /v1/sync-connectors |
| `sync.connector.manage` | Create, edit, pause connectors, field ownership, conflict policy | workspace,team | - | internal | `sync_connectors` | security | /v1/sync-connectors |
| `sync.conflict.resolve` | Manual review queue | workspace,team | - | internal | `sync_connectors` | log | POST /v1/sync-connectors/{id}/conflicts/{c} |
| `sync.unlink` | Unlink a synced item | workspace,team | - | internal | `sync_connectors` | log | POST /v1/issues/{id}/unlink-sync |
| `export.view` | Export a list or saved view (CSV, JSON, XLSX) respecting viewer permissions | workspace,team | - | internal | `export` | log | POST /v1/exports kind=view |
| `export.workspace` | Full workspace export | workspace | - | internal | `export_full` | security | POST /v1/exports kind=workspace |
| `export.compat` | Linear- and Jira-style CSV | workspace | - | internal | `export` | log | POST /v1/exports format=linear,jira |
| `export.scheduled.manage` | Scheduled exports and reports | workspace,team | - | internal | `scheduled_reports` | security | /v1/export-schedules |
| `export.customer_data` | Include customer data without redaction | workspace,customer | - | internal | `export` | security | exports redact=false |
| `export.download` | Download a finished export file | workspace | own_only | internal | `export` | log | GET /v1/exports/{id} |
| `audit.read` | Read audit log | workspace,team,project | - | internal | `audit_log` | log | GET /v1/audit-events |
| `audit.entity.read` | Audit trail link from an entity | workspace,team,project | - | internal | `audit_log` | log | GET /v1/audit-events?target= |
| `audit.export` | Export audit log | workspace | - | internal | `audit_log` | security | GET /v1/audit-events?format=csv |
| `audit.verify` | Verify hash chain | workspace | - | internal | `audit_log` | log | POST /v1/audit-events/verify |
| `audit.siem.manage` | Configure SIEM sinks | workspace | - | internal | `audit_siem` | security | /v1/audit-sinks |
| `retention.read` | Read retention policies | workspace | - | internal | `retention` | none | GET /v1/retention-policies |
| `retention.manage` | Edit retention policies | workspace,team | - | internal | `retention` | security | PUT /v1/retention-policies |

### 2.15 Translation and glossary (`i18n`, 6 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `translation.use` | Translate content on demand, show original | workspace,customer | - | internal/customer/guest | `translation` | none | POST /v1/translate |
| `translation.reply_preview` | Translate-my-reply preview | workspace,team | - | internal | `translation` | none | POST /v1/translate/preview |
| `translation.provider.manage` | Providers, keys, budget cap, privacy toggle | workspace | - | internal | `translation` | security | /v1/translation/providers |
| `translation.glossary.read` | Read glossary and applied-terms tester | workspace,team,customer | - | internal | `translation` | none | GET /v1/glossaries; POST /v1/translate/test |
| `translation.glossary.manage` | Glossary entries, import and export | workspace,team,customer | - | internal | `translation` | log | /v1/glossaries |
| `translation.usage.read` | Usage and cache hit rate | workspace | - | internal | `translation` | none | GET /v1/translation/usage |

### 2.16 Workspace, teams, blueprints, config (`workspace`, 34 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `workspace.read` | Read workspace name, branding, terminology, regional (shell needs it) | workspace | - | internal/customer/guest | `core` | none | GET /v1/workspace |
| `workspace.settings.edit` | Edit general settings, shell defaults and locks | workspace | - | internal | `core` | log | PATCH /v1/workspace |
| `workspace.terminology.manage` | Rename terms per language | workspace | - | internal | `terminology` | log | PUT /v1/workspace/terminology |
| `workspace.branding.manage` | Logo, theme tokens, email branding, legal text | workspace | - | internal | `custom_branding` | log | PUT /v1/workspace/branding |
| `workspace.domain.manage` | Custom domain verification | workspace | - | internal | `custom_domain` | security | POST /v1/workspace/domains/verify |
| `workspace.regional.manage` | Languages, timezone, formats, business hours | workspace | - | internal | `core` | log | PUT /v1/workspace/regional |
| `workspace.delete` | Delete workspace | workspace | - | internal | `core` | security | DELETE /v1/workspace |
| `workspace.owner.transfer` | Transfer ownership | workspace | - | internal | `core` | security | POST /v1/workspace/transfer-ownership |
| `blueprint.read` | List and preview blueprints | workspace | - | internal | `core` | none | GET /v1/blueprints |
| `blueprint.apply` | Apply blueprint (merge preview and additive re-apply) | workspace | - | internal | `core` | security | POST /v1/blueprints/{id}/apply |
| `blueprint.manage` | Save configuration as custom blueprint | workspace,team | - | internal | `blueprint_custom` | log | POST /v1/blueprints |
| `blueprint.export` | Export blueprint package | workspace | - | internal | `blueprint_share` | log | GET /v1/blueprints/{id}/export |
| `blueprint.import` | Import blueprint file or URL | workspace | - | internal | `blueprint_share` | security | POST /v1/blueprints/import |
| `config.version.read` | Config drafts, diffs, version history (workflow, fields, roles, rules) | workspace | - | internal | `draft_publish` | none | GET /v1/config/versions |
| `config.version.restore` | Restore a published config version | workspace | - | internal | `draft_publish` | security | POST /v1/config/versions/{id}/restore |
| `config.export` | Export configuration as code | workspace | - | internal | `config_as_code` | security | GET /v1/config/export |
| `config.import` | Import configuration as code | workspace | - | internal | `config_as_code` | security | POST /v1/config/import |
| `team.read` | See teams (private teams only for members) | workspace,team | - | internal/guest | `core` | none | GET /v1/teams |
| `team.create` | Create team | workspace | - | internal | `core` | log | POST /v1/teams |
| `team.edit` | Edit team general, private flag, reorder | workspace,team | - | internal | `core` | log | PATCH /v1/teams/{id} |
| `team.key.change` | Change team key | workspace,team | - | internal | `core` | security | PATCH /v1/teams/{id} key |
| `team.archive` | Archive team with issue disposition | workspace,team | - | internal | `core` | security | POST /v1/teams/{id}/archive |
| `team.reparent` | Re-parent team with inheritance preview | workspace,team | - | internal | `core` | log | PATCH /v1/teams/{id} parent |
| `team.private.view_all` | See private teams in admin without membership | workspace | - | internal | `core` | security | GET /v1/teams?include_private=true |
| `team.member.manage` | Add or remove team members and team roles | workspace,team | - | internal | `core` | log | /v1/teams/{id}/members |
| `team.settings.read` | Read effective team settings with source | workspace,team | - | internal | `core` | none | GET /v1/teams/{id}/settings |
| `team.settings.workflow.edit` | Default workflow, transition mode, triage on/off link, duplicate behaviour | workspace,team | - | internal | `core` | log | PATCH /v1/teams/{id}/settings workflow |
| `team.settings.cycles.edit` | Cycle settings | workspace,team | - | internal | `core` | log | PATCH settings cycles |
| `team.settings.triage.edit` | Triage settings and routing | workspace,team | - | internal | `core` | log | PATCH settings triage |
| `team.settings.estimates.edit` | Estimate scale, time tracking switches | workspace,team | - | internal | `core` | log | PATCH settings estimates |
| `team.settings.servicedesk.edit` | Service desk, SLA policy link, visibility, CSAT switch | workspace,team | - | internal | `service_desk` | log | PATCH settings servicedesk |
| `team.settings.defaults.edit` | Default assignee, labels, templates, role-field defaults | workspace,team | - | internal | `core` | log | PATCH settings defaults |
| `team.settings.git.edit` | Linked repositories, branch format, status mapping | workspace,team | - | internal | `integrations_git` | log | PATCH settings git |
| `team.settings.collaboration.edit` | Collaboration, assignee display to customers, notification defaults | workspace,team | - | internal | `core` | log | PATCH settings collaboration |

### 2.17 Members, roles, groups, realms, security, access tools (`access`, 34 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `member.read` | Member directory, pickers, mentions, profiles | workspace,team,project | - | internal | `core` | none | GET /v1/members |
| `member.invite` | Invite internal members | workspace,team | - | internal | `core` | security | POST /v1/invitations |
| `member.invite.guest` | Invite guests with expiry | workspace,team,project,customer | - | internal | `guest_access` | security | POST /v1/invitations type=guest |
| `member.invite.customer` | Staff invite customer users | workspace,customer | - | internal | `customers` | security | POST /v1/invitations type=customer |
| `invitation.manage` | List, resend, revoke, bulk CSV invitations | workspace,team | - | internal | `core` | log | /v1/invitations |
| `member.suspend` | Suspend or reactivate member | workspace | - | internal | `core` | security | POST /v1/members/{id}/suspend |
| `member.remove` | Remove member | workspace | - | internal | `core` | security | DELETE /v1/members/{id} |
| `member.role.assign` | Create scoped role assignments with expiry (workspace, team, project, customer) | workspace,team,project,customer | - | internal | `core` | security | POST /v1/members/{id}/assignments |
| `member.admin.manage` | Grant or revoke Admin role | workspace | - | internal | `core` | security | assignments role=admin |
| `member.owner.manage` | Grant or revoke Owner role (last owner protected) | workspace | - | internal | `core` | security | assignments role=owner |
| `group.read` | Read groups | workspace | - | internal | `groups` | none | GET /v1/groups |
| `group.manage` | Create groups, membership, grant roles to groups | workspace | - | internal | `groups` | security | /v1/groups |
| `role.read` | Read roles, matrix, atom catalogue | workspace | - | internal | `core` | none | GET /v1/roles, /v1/permissions |
| `role.manage` | Edit role drafts, clone, delete custom roles | workspace | - | internal | `custom_roles` | security | POST/PATCH /v1/roles |
| `role.override.manage` | Scoped overrides (team, project, issue type, transition, field, customer, label) | workspace,team,project | - | internal | `custom_roles` | security | /v1/roles/{id}/overrides |
| `role.publish` | Publish role drafts with impact preview | workspace | - | internal | `custom_roles` | security | POST /v1/roles/{id}/publish |
| `role.import_export` | Role JSON import and export | workspace | - | internal | `custom_roles` | security | /v1/roles/export, /import |
| `realm.read` | Read auth realms | workspace | - | internal | `auth_realms` | none | GET /v1/auth-realms |
| `realm.manage` | Add, edit, enable realms per member type | workspace | - | internal | `auth_realms` | security | /v1/auth-realms |
| `realm.test` | Test login of a realm | workspace | - | internal | `auth_realms` | log | POST /v1/auth-realms/{id}/test |
| `scim.manage` | SCIM tokens and group-to-role mapping | workspace | - | internal | `scim` | security | /v1/scim/config |
| `security_policy.read` | Read security policy | workspace | - | internal | `core` | none | GET /v1/workspace/security-policy |
| `security_policy.manage` | 2FA, SSO enforcement, IP allow-list, session age, guest and signup rules | workspace | - | internal | `core` | security | PUT /v1/workspace/security-policy |
| `access.request.create` | Request access with a reason (not customers) | workspace,team,project | - | internal | `access_tools` | log | POST /v1/access-requests |
| `access.request.read` | See access requests routed to me | workspace,team | - | internal | `access_tools` | log | GET /v1/access-requests |
| `access.request.review` | Approve (role, expiry) or deny access request | workspace,team | - | internal | `access_tools` | security | POST /v1/access-requests/{id}/review |
| `elevation.grant` | Grant temporary elevation (max duration from policy, default 24 h) | workspace,team,project | - | internal | `access_tools` | security | POST /v1/elevations |
| `elevation.revoke` | End an elevation early | workspace,team,project | - | internal | `access_tools` | security | DELETE /v1/elevations/{id} |
| `elevation.read` | List elevations | workspace | - | internal | `access_tools` | log | GET /v1/elevations |
| `view_as.use` | View as user or role (read-only, banner, audited) | workspace | - | internal | `access_tools` | security | POST /v1/view-as |
| `authz.explain.any` | Explain a decision for any user | workspace | - | internal | `access_tools` | security | POST /v1/authz/explain actor=other |
| `access_review.read` | Read access review reports | workspace | - | internal | `access_reviews` | log | GET /v1/access-reviews |
| `access_review.manage` | Schedule reviews and sign off | workspace | - | internal | `access_reviews` | security | POST /v1/access-reviews |
| `access_review.export` | Export review CSV | workspace | - | internal | `access_reviews` | security | GET /v1/access-reviews/{id}?format=csv |

### 2.18 Billing, plan, instance (`billing`, 11 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `billing.read` | See plan, seats, invoices (SaaS) | workspace | - | internal | `billing` | log | GET /v1/billing |
| `billing.manage` | Change plan, seats, payment method | workspace | - | internal | `billing` | security | PATCH /v1/billing |
| `plan.usage.read` | Plan limits, usage and entitlements page | workspace | - | internal | `core` | none | GET /v1/workspace/usage |
| `instance.console.access` | Open instance admin console (INSTANCE scope, not role-grantable) | instance | - | internal | `instance_admin` | security | /instance/* |
| `instance.workspace.manage` | Create, suspend, delete workspaces, bootstrap | instance | - | internal | `instance_admin` | security | /v1/instance/workspaces |
| `instance.settings.manage` | Global limits, upload cap, multi-company mode, branding defaults | instance | - | internal | `instance_admin` | security | /v1/instance/settings |
| `instance.plan.assign` | Set workspace plan and entitlement overrides | instance | - | internal | `instance_admin` | security | /v1/instance/plans |
| `instance.license.manage` | Upload or renew licence file (on-prem) | instance | - | internal | `instance_admin` | security | /v1/instance/license |
| `instance.health.read` | Health, queues, versions | instance | - | internal | `instance_admin` | none | GET /v1/instance/health |
| `instance.user.manage` | Global user records, suspend globally | instance | - | internal | `instance_admin` | security | /v1/instance/users |
| `instance.audit.read` | Cross-workspace operator audit | instance | - | internal | `instance_admin` | security | GET /v1/instance/audit |

### 2.19 Search (`search`, 4 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `search.use` | Quick search and results page, results pre-filtered by visibility | workspace,customer | same_customer | internal/customer/guest | `core` | none | GET /v1/search; `/` |
| `search.semantic` | Semantic and natural-language search | workspace | - | internal | `ai` | none | GET /v1/search?mode=semantic |
| `search.attachments` | Search extracted attachment text | workspace | - | internal | `search_attachments` | none | GET /v1/search?scope=attachments |
| `search.reindex` | Rebuild search and embeddings | workspace | - | internal | `core` | log | POST /v1/search/reindex |

### 2.20 AI features and loops (later phase) (`ai`, 12 atoms)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `ai.use` | Summaries, natural-language filters, command menu AI prompt | workspace,team | - | internal | `ai` | log | POST /v1/ai/* |
| `ai.triage.suggest` | Suggested labels, priority, assignee in triage | workspace,team | - | internal | `ai` | log | GET /v1/issues/{id}/ai/triage |
| `ai.reply.draft` | Reply drafts for agents | workspace,team | - | internal | `ai` | log | POST /v1/issues/{id}/ai/reply |
| `ai.duplicate.detect` | Embedding-based duplicate hints | workspace | - | internal | `ai` | none | GET /v1/issues/similar?mode=semantic |
| `ai.provider.manage` | Bedrock or API-key provider, token budgets | workspace | - | internal | `ai` | security | /v1/ai/providers |
| `ai.usage.read` | AI usage dashboard | workspace | - | internal | `ai` | none | GET /v1/ai/usage |
| `agent.assign` | Assign or delegate to agent app users | workspace,team,project | - | internal | `ai_agents` | log | PATCH assignees with app_user |
| `loop.read` | Read loops and run history | workspace,team | - | internal | `loops` | none | GET /v1/loops |
| `loop.manage` | Create, edit, publish loops | workspace,team | own_only | internal | `loops` | log | /v1/loops |
| `loop.run` | Trigger or pause a loop run | workspace,team | - | internal | `loops` | log | POST /v1/loops/{id}/run |
| `loop.capability.grant` | Grant loop capabilities: team scope, code access, web access | workspace,team | - | internal | `loops` | security | PUT /v1/loops/{id}/capabilities |
| `loop.budget.manage` | Per-loop AI budget | workspace,team | - | internal | `loops` | security | PUT /v1/loops/{id}/budget |

---

## 3. Default grant matrix for the 12 built-in roles

### 3.1 Roles
| Code | Role | Member type | Blueprint default assignment scope | Notes |
|---|---|---|---|---|
| OW | Owner | internal | workspace | Billing, plan, delete workspace, manage admins, rule limit raise. At least one required (last-owner protection). |
| AD | Admin | internal | workspace | Everything except billing, ownership transfer, workspace delete, admin and owner management, `rule.limit.raise`. |
| DV | Developer | internal | team (all dev teams) | Works issues, sees internal data. Own-only on destructive actions. |
| DL | Developer lead | internal | **team** (decided Nov 16: team-scoped) | Developer plus workflow draft edits, gates and gate override, components, reassign, triage. Cannot publish workflows (Admin publishes). |
| QA | QA | internal | team | Create and verify, versions and environment options, release management. |
| PM | Product manager | internal | workspace | Projects, roadmap, cycles, priorities, views, dashboards, customers read and requests. |
| SA | Support agent | internal | team (support teams) | Tickets, external and internal comments, canned, macros, queue, SLA override. |
| SL | Support lead | internal | team (support teams) | Support agent plus queue and SLA policy, canned and macros shared, CSAT, customer management, KB publishing. |
| VW | Viewer | internal | workspace | Read-only including dashboards. Holds no write atom. |
| CA | Customer admin | customer | customer (own org) | Own org users, own org tickets, create tickets. |
| CU | Customer user | customer | customer (own org) | Create and see tickets per visibility mode, external comments only. |
| GU | Guest | guest | project, customer or shared issue; time-boxed | Read and comment on shared items; assignment `access_level` clamps to read or comment. |
### 3.2 How to read the tables
Cell values: **A** allow, **D** deny, **C:ock** allow with condition(s) `o` own_only, `c` same_customer, `k` status_category_in (the exact status categories for `k` are set at assignment time; blueprint defaults use none), **O** open by default (dynamic families: allowed for internal members who hold the coarse atom unless denied or closed), **·** not granted (inherit, resolves to deny). The blueprints ship **no explicit Deny cells**; deny rows are what admins add for restrictions (transition, field, label, customer, issue type scopes). Customer, guest cells are further limited by visibility predicates and field config (1.2, 1.6).
Transitions are open by default (decided R7.6): there is no seeded `workflow.transition.*.*` row; internal roles holding `issue.transition` get **O**; Viewer lacks `issue.transition`; customer and guest roles use `issue.reopen` only.

### 3.3 Issues

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `issue.read` | A | A | A | A | A | A | A | A | A | C:c | C:c | A |
| `issue.create` | A | A | A | A | A | A | A | A | · | A | A | · |
| `issue.update` | A | A | A | A | A | A | A | A | · | C:c | C:o | · |
| `issue.delete` | A | A | C:o | A | C:o | A | C:o | A | · | · | · | · |
| `issue.restore` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.archive` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.purge` | A | A | · | · | · | · | · | · | · | · | · | · |
| `issue.move_team` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.type.change` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.transition` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.reopen` | A | A | A | A | A | A | A | A | · | C:ck | C:ock | · |
| `issue.assign.self` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.triage` | A | A | · | A | · | A | A | A | · | · | · | · |
| `issue.merge` | A | A | · | A | · | · | A | A | · | · | · | · |
| `issue.bulk_update` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.relation.manage` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.checklist.manage` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.subscribe` | A | A | A | A | A | A | A | A | A | A | A | A |
| `issue.subscriber.manage` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.share.guest` | A | A | · | A | · | A | · | A | · | · | · | · |
| `issue.visibility.customer.set` | A | A | · | A | · | · | A | A | · | · | · | · |
| `issue.history.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `issue.description_history.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `issue.description_history.restore` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.git_link.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `issue.git_link.manage` | A | A | A | A | A | A | A | A | · | · | · | · |
| `git.branch.create` | A | A | A | A | A | · | · | · | · | · | · | · |
| `issue.template.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `issue.template.manage` | A | A | · | A | · | A | · | A | · | · | · | · |

### 3.4 Comments

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `comment.read.external` | A | A | A | A | A | A | A | A | A | C:c | C:c | A |
| `comment.read.internal` | A | A | A | A | A | A | A | A | A | · | · | · |
| `comment.create.external` | A | A | A | A | A | A | A | A | · | C:c | C:c | A |
| `comment.create.internal` | A | A | A | A | A | A | A | A | · | · | · | · |
| `comment.edit` | A | A | C:o | C:o | C:o | C:o | C:o | A | · | C:o | C:o | C:o |
| `comment.delete` | A | A | C:o | A | C:o | C:o | C:o | A | · | C:o | C:o | C:o |
| `comment.visibility.change` | A | A | · | A | · | · | C:o | A | · | · | · | · |
| `comment.react` | A | A | A | A | A | A | A | A | A | A | A | A |
| `comment.thread.resolve` | A | A | A | A | A | A | A | A | · | · | · | · |
| `comment.inline.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `comment.settings.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.5 Attachments

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `attachment.read` | A | A | A | A | A | A | A | A | A | C:c | C:c | A |
| `attachment.read.internal` | A | A | A | A | A | A | A | A | A | · | · | · |
| `attachment.upload` | A | A | A | A | A | A | A | A | · | C:c | C:c | · |
| `attachment.visibility.set` | A | A | A | A | A | A | A | A | · | · | · | · |
| `attachment.delete` | A | A | C:o | A | C:o | C:o | C:o | A | · | C:o | C:o | · |
| `attachment.limit.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.6 Worklogs and time

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `worklog.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `worklog.read.customer` | A | A | A | A | A | A | A | A | A | C:c | C:c | · |
| `worklog.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `worklog.edit` | A | A | C:o | A | C:o | A | C:o | A | · | · | · | · |
| `worklog.delete` | A | A | C:o | A | C:o | A | C:o | A | · | · | · | · |
| `worklog.visibility.set` | A | A | · | A | · | A | A | A | · | · | · | · |

### 3.7 Workflow, transitions, issue types, gates

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `workflow.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `workflow.edit` | A | A | · | A | · | · | · | · | · | · | · | · |
| `workflow.publish` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workflow.transitions.edit` | A | A | · | A | · | · | · | · | · | · | · | · |
| `workflow.status.delete` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workflow.status.visibility.manage` | A | A | · | A | · | · | · | · | · | · | · | · |
| `workflow.transition.<from>.<to>` | O | O | O | O | O | O | O | O | · | · | · | · |
| `issue_type.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `issue_type.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `issue_type.enable` | A | A | · | A | · | · | · | · | · | · | · | · |
| `gate.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `gate.manage` | A | A | · | A | · | · | · | · | · | · | · | · |
| `gate.override` | A | A | · | A | · | · | · | · | · | · | · | · |

### 3.8 Fields

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `field.config.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `field.definition.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `field.definition.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `field.convert` | A | A | · | · | · | · | · | · | · | · | · | · |
| `field.backfill` | A | A | · | · | · | · | · | · | · | · | · | · |
| `field.usage.read` | A | A | · | A | · | A | · | · | · | · | · | · |
| `field.config.edit` | A | A | · | · | · | · | · | · | · | · | · | · |
| `field.config.publish` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role_field.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role_field.defaults.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `field.<key>.view` | O | O | O | O | O | O | O | O | O | A | A | A |
| `field.<key>.edit` | O | O | O | O | O | O | O | O | · | C:c | C:o | · |

### 3.9 Labels, components, releases

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `label.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `label.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `label.edit` | A | A | · | A | · | A | · | A | · | · | · | · |
| `label.delete` | A | A | · | · | · | · | · | · | · | · | · | · |
| `label.assign` | A | A | A | A | A | A | A | A | · | · | · | · |
| `label.system.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `component.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `component.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `version.read` | A | A | A | A | A | A | A | A | A | A | A | · |
| `version.manage` | A | A | · | A | A | A | · | · | · | · | · | · |
| `environment.manage` | A | A | · | A | A | · | · | · | · | · | · | · |

### 3.10 Projects, milestones, cycles, releases, roadmap

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `project.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `project.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `project.edit` | A | A | C:o | A | C:o | A | · | · | · | · | · | · |
| `project.delete` | A | A | · | · | · | A | · | · | · | · | · | · |
| `project.archive` | A | A | · | · | · | A | · | · | · | · | · | · |
| `project.member.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `project.update.post` | A | A | C:o | A | · | A | · | · | · | · | · | · |
| `project.dependency.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `project.resource.manage` | A | A | C:o | A | · | A | · | · | · | · | · | · |
| `project.template.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `milestone.manage` | A | A | C:o | A | · | A | · | · | · | · | · | · |
| `cycle.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `cycle.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `cycle.complete` | A | A | · | A | · | A | · | · | · | · | · | · |
| `cycle.capacity.edit` | A | A | C:o | A | C:o | A | · | · | · | · | · | · |
| `cycle.review.edit` | A | A | · | A | · | A | · | · | · | · | · | · |
| `release.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `release.manage` | A | A | · | A | A | A | · | · | · | · | · | · |
| `release.notes.publish` | A | A | · | A | · | A | · | · | · | · | · | · |
| `roadmap.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `roadmap.share.manage` | A | A | · | · | · | A | · | · | · | · | · | · |
| `roadmap.export` | A | A | A | A | A | A | A | A | A | · | · | · |

### 3.11 Views, dashboards, documents, knowledge base

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `view.read` | A | A | A | A | A | A | A | A | A | C:c | C:c | A |
| `view.create` | A | A | A | A | A | A | A | A | A | · | · | · |
| `view.share` | A | A | A | A | A | A | A | A | · | · | · | · |
| `view.share.customer` | A | A | · | · | · | · | · | A | · | · | · | · |
| `view.edit` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · | · |
| `view.delete` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · | · |
| `view.version.restore` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · | · |
| `view.share_link.manage` | A | A | · | A | · | A | · | A | · | · | · | · |
| `view.public_snapshot` | A | A | · | · | · | · | · | · | · | · | · | · |
| `view.pin` | A | A | · | A | · | A | · | A | · | · | · | · |
| `view.subscribe` | A | A | A | A | A | A | A | A | A | · | · | · |
| `dashboard.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `dashboard.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `dashboard.edit` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · | · |
| `dashboard.delete` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · | · |
| `dashboard.share` | A | A | C:o | A | C:o | A | C:o | A | · | · | · | · |
| `dashboard.share_link.manage` | A | A | · | · | · | A | · | A | · | · | · | · |
| `dashboard.schedule.manage` | A | A | · | A | · | A | · | A | · | · | · | · |
| `analytics.query` | A | A | A | A | A | A | A | A | A | · | · | · |
| `bi.access.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `doc.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `doc.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `doc.edit` | A | A | A | A | A | A | A | A | · | · | · | · |
| `doc.delete` | A | A | C:o | A | C:o | A | C:o | C:o | · | · | · | · |
| `doc.comment` | A | A | A | A | A | A | A | A | · | · | · | · |
| `doc.history.restore` | A | A | A | A | A | A | A | A | · | · | · | · |
| `doc.template.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `kb.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `kb.read.internal` | A | A | A | A | A | A | A | A | A | · | · | · |
| `kb.author` | A | A | · | A | · | A | A | A | · | · | · | · |
| `kb.review` | A | A | · | · | · | A | · | A | · | · | · | · |
| `kb.publish` | A | A | · | · | · | · | · | A | · | · | · | · |
| `kb.delete` | A | A | · | · | · | · | · | A | · | · | · | · |
| `kb.category.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `kb.feedback.create` | A | A | A | A | A | A | A | A | A | A | A | A |
| `kb.feedback.read` | A | A | · | · | · | A | A | A | · | · | · | · |
| `kb.public_site.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.12 Customers, requests, queue, SLA, macros, canned, CSAT

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `customer.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `customer.org.read` | · | · | · | · | · | · | · | · | · | C:c | C:c | · |
| `customer.create` | A | A | · | · | · | A | A | A | · | · | · | · |
| `customer.edit` | A | A | · | · | · | A | · | A | · | · | · | · |
| `customer.delete` | A | A | · | · | · | · | · | A | · | · | · | · |
| `customer.merge` | A | A | · | · | · | · | · | A | · | · | · | · |
| `customer.financial.read` | A | A | · | · | · | A | · | A | · | · | · | · |
| `customer.financial.edit` | A | A | · | · | · | A | · | A | · | · | · | · |
| `customer.contact.manage` | A | A | · | · | · | A | A | A | · | · | · | · |
| `customer.note.manage` | A | A | · | · | · | A | A | A | · | · | · | · |
| `customer.visibility.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `customer.tier.manage` | A | A | · | · | · | A | · | A | · | · | · | · |
| `customer.health.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `customer.domain.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `customer.import` | A | A | · | · | · | · | · | A | · | · | · | · |
| `customer.org.member.manage` | A | A | · | · | · | · | · | · | · | C:c | · | · |
| `customer_request.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `customer_request.create` | A | A | A | A | A | A | A | A | · | · | · | · |
| `customer_request.edit` | A | A | C:o | C:o | C:o | A | C:o | A | · | · | · | · |
| `customer_request.delete` | A | A | · | · | · | A | · | A | · | · | · | · |
| `customer_request.link` | A | A | A | A | A | A | A | A | · | · | · | · |
| `servicedesk.read` | A | A | · | A | · | A | A | A | A | · | · | · |
| `servicedesk.queue.claim` | A | A | · | · | · | · | A | A | · | · | · | · |
| `servicedesk.queue.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `servicedesk.presence` | A | A | · | A | · | · | A | A | · | · | · | · |
| `sla.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `sla.policy.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `sla.calendar.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `sla.escalation.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `sla.override` | A | A | · | A | · | · | A | A | · | · | · | · |
| `sla.recalculate` | A | A | · | · | · | · | · | A | · | · | · | · |
| `sla.report.read` | A | A | · | A | · | A | · | A | A | · | · | · |
| `macro.read` | A | A | · | A | · | A | A | A | · | · | · | · |
| `macro.run` | A | A | · | · | · | · | A | A | · | · | · | · |
| `macro.manage` | A | A | · | · | · | · | C:o | A | · | · | · | · |
| `canned.read` | A | A | A | A | A | A | A | A | · | · | · | · |
| `canned.manage` | A | A | · | · | · | · | C:o | A | · | · | · | · |
| `csat.read` | A | A | · | A | · | A | C:o | A | A | · | · | · |
| `csat.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `csat.respond` | · | · | · | · | · | · | · | · | · | C:c | C:c | · |

### 3.13 Notifications and personal baseline

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `notification.defaults.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `notification.override.user` | A | A | · | · | · | · | · | · | · | · | · | · |
| `notification.lock.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `me.profile.edit` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.prefs.edit` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.notifications.manage` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.favorites.manage` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.drafts.manage` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.sessions.manage` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.permissions.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `me.layout.edit` | A | A | A | A | A | A | A | A | A | · | · | · |

### 3.14 Rules and automation

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `rule.read` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.create` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.edit` | A | A | · | C:o | · | C:o | · | C:o | · | · | · | · |
| `rule.delete` | A | A | · | C:o | · | C:o | · | C:o | · | · | · | · |
| `rule.publish` | A | A | · | C:o | · | · | · | C:o | · | · | · | · |
| `rule.enable` | A | A | · | C:o | · | C:o | · | C:o | · | · | · | · |
| `rule.test` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.test.live` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.run.read` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.usage.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.template.use` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.order.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.runas.system` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.runas.restricted` | A | A | · | A | · | · | · | A | · | · | · | · |
| `rule.limit.raise` | A | · | · | · | · | · | · | · | · | · | · | · |
| `rule.webhook_in.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `channel_route.manage` | A | A | · | A | · | · | · | A | · | · | · | · |

### 3.15 Integrations, webhooks, API keys, OAuth, MCP, email

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `integration.read` | A | A | · | A | · | · | · | · | · | · | · | · |
| `integration.git.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `integration.slack.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `integration.teams.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `integration.email.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `integration.credentials.rotate` | A | A | · | · | · | · | · | · | · | · | · | · |
| `integration.account.link` | A | A | A | A | A | A | A | A | A | · | · | · |
| `email.address.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `email.domain.verify` | A | A | · | · | · | · | · | · | · | · | · | · |
| `email.template.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `email.suppression.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `webhook.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `webhook.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `webhook.secret.rotate` | A | A | · | · | · | · | · | · | · | · | · | · |
| `webhook.redeliver` | A | A | · | · | · | · | · | · | · | · | · | · |
| `webhook.internal.enable` | A | A | · | · | · | · | · | · | · | · | · | · |
| `apikey.personal.manage` | A | A | A | A | A | A | A | A | A | · | · | · |
| `apikey.workspace.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `apikey.read.all` | A | A | · | · | · | · | · | · | · | · | · | · |
| `apikey.revoke.any` | A | A | · | · | · | · | · | · | · | · | · | · |
| `oauth_app.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `oauth_app.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `oauth_app.approve` | A | A | · | · | · | · | · | · | · | · | · | · |
| `oauth_grant.revoke` | A | A | · | · | · | · | · | · | · | · | · | · |
| `oauth.authorize` | A | A | A | A | A | A | A | A | · | · | · | · |
| `mcp.use` | A | A | A | A | A | A | A | A | A | · | · | · |
| `mcp.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `api.usage.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `api.explorer.use` | A | A | A | A | A | · | · | · | · | · | · | · |

### 3.16 Import, sync, export, audit, retention

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `import.create` | A | A | · | · | · | · | · | · | · | · | · | · |
| `import.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `import.rollback` | A | A | · | · | · | · | · | · | · | · | · | · |
| `import.bypass_gates` | A | A | · | · | · | · | · | · | · | · | · | · |
| `sync.connector.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `sync.connector.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `sync.conflict.resolve` | A | A | · | A | · | · | · | · | · | · | · | · |
| `sync.unlink` | A | A | · | A | · | · | · | · | · | · | · | · |
| `export.view` | A | A | · | A | · | A | · | A | A | · | · | · |
| `export.workspace` | A | A | · | · | · | · | · | · | · | · | · | · |
| `export.compat` | A | A | · | · | · | · | · | · | · | · | · | · |
| `export.scheduled.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `export.customer_data` | A | A | · | · | · | · | · | · | · | · | · | · |
| `export.download` | A | A | C:o | C:o | C:o | C:o | C:o | C:o | C:o | · | · | · |
| `audit.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `audit.entity.read` | A | A | · | A | · | · | · | · | · | · | · | · |
| `audit.export` | A | A | · | · | · | · | · | · | · | · | · | · |
| `audit.verify` | A | A | · | · | · | · | · | · | · | · | · | · |
| `audit.siem.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `retention.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `retention.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.17 Translation and glossary

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `translation.use` | A | A | A | A | A | A | A | A | A | A | A | A |
| `translation.reply_preview` | A | A | · | · | · | · | A | A | · | · | · | · |
| `translation.provider.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `translation.glossary.read` | A | A | · | A | · | A | A | A | · | · | · | · |
| `translation.glossary.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `translation.usage.read` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.18 Workspace, teams, blueprints, config

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `workspace.read` | A | A | A | A | A | A | A | A | A | A | A | A |
| `workspace.settings.edit` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workspace.terminology.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workspace.branding.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workspace.domain.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workspace.regional.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `workspace.delete` | A | · | · | · | · | · | · | · | · | · | · | · |
| `workspace.owner.transfer` | A | · | · | · | · | · | · | · | · | · | · | · |
| `blueprint.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `blueprint.apply` | A | A | · | · | · | · | · | · | · | · | · | · |
| `blueprint.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `blueprint.export` | A | A | · | · | · | · | · | · | · | · | · | · |
| `blueprint.import` | A | A | · | · | · | · | · | · | · | · | · | · |
| `config.version.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `config.version.restore` | A | A | · | · | · | · | · | · | · | · | · | · |
| `config.export` | A | A | · | · | · | · | · | · | · | · | · | · |
| `config.import` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.read` | A | A | A | A | A | A | A | A | A | · | · | A |
| `team.create` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.edit` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.key.change` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.archive` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.reparent` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.private.view_all` | A | A | · | · | · | · | · | · | · | · | · | · |
| `team.member.manage` | A | A | · | A | · | · | · | · | · | · | · | · |
| `team.settings.read` | A | A | · | A | · | A | · | A | · | · | · | · |
| `team.settings.workflow.edit` | A | A | · | A | · | · | · | · | · | · | · | · |
| `team.settings.cycles.edit` | A | A | · | A | · | A | · | · | · | · | · | · |
| `team.settings.triage.edit` | A | A | · | A | · | A | · | · | · | · | · | · |
| `team.settings.estimates.edit` | A | A | · | A | · | A | · | · | · | · | · | · |
| `team.settings.servicedesk.edit` | A | A | · | · | · | · | · | A | · | · | · | · |
| `team.settings.defaults.edit` | A | A | · | A | · | A | · | A | · | · | · | · |
| `team.settings.git.edit` | A | A | · | A | · | · | · | · | · | · | · | · |
| `team.settings.collaboration.edit` | A | A | · | A | · | · | · | A | · | · | · | · |

### 3.19 Members, roles, groups, realms, security, access tools

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `member.read` | A | A | A | A | A | A | A | A | A | · | · | · |
| `member.invite` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.invite.guest` | A | A | · | A | · | A | · | · | · | · | · | · |
| `member.invite.customer` | A | A | · | · | · | · | A | A | · | · | · | · |
| `invitation.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.suspend` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.remove` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.role.assign` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.admin.manage` | A | · | · | · | · | · | · | · | · | · | · | · |
| `member.owner.manage` | A | · | · | · | · | · | · | · | · | · | · | · |
| `group.read` | A | A | · | A | · | A | · | A | · | · | · | · |
| `group.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role.override.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role.publish` | A | A | · | · | · | · | · | · | · | · | · | · |
| `role.import_export` | A | A | · | · | · | · | · | · | · | · | · | · |
| `realm.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `realm.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `realm.test` | A | A | · | · | · | · | · | · | · | · | · | · |
| `scim.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security_policy.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security_policy.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `access.request.create` | A | A | A | A | A | A | A | A | A | · | · | · |
| `access.request.read` | A | A | · | A | · | · | · | · | · | · | · | · |
| `access.request.review` | A | A | · | A | · | · | · | · | · | · | · | · |
| `elevation.grant` | A | A | · | · | · | · | · | · | · | · | · | · |
| `elevation.revoke` | A | A | · | · | · | · | · | · | · | · | · | · |
| `elevation.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `view_as.use` | A | A | · | · | · | · | · | · | · | · | · | · |
| `authz.explain.any` | A | A | · | · | · | · | · | · | · | · | · | · |
| `access_review.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `access_review.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `access_review.export` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.20 Billing, plan, instance

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `billing.read` | A | · | · | · | · | · | · | · | · | · | · | · |
| `billing.manage` | A | · | · | · | · | · | · | · | · | · | · | · |
| `plan.usage.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `instance.console.access` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.workspace.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.settings.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.plan.assign` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.license.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.health.read` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.user.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.audit.read` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |

### 3.21 Search

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `search.use` | A | A | A | A | A | A | A | A | A | C:c | C:c | A |
| `search.semantic` | A | A | A | A | A | A | A | A | A | · | · | · |
| `search.attachments` | A | A | A | A | A | A | A | A | A | · | · | · |
| `search.reindex` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.22 AI features and loops (later phase)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `ai.use` | A | A | A | A | A | A | A | A | · | · | · | · |
| `ai.triage.suggest` | A | A | · | A | · | A | A | A | · | · | · | · |
| `ai.reply.draft` | A | A | · | · | · | · | A | A | · | · | · | · |
| `ai.duplicate.detect` | A | A | A | A | A | A | A | A | · | · | · | · |
| `ai.provider.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `ai.usage.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `agent.assign` | A | A | A | A | A | A | A | A | · | · | · | · |
| `loop.read` | A | A | · | A | · | A | · | · | · | · | · | · |
| `loop.manage` | A | A | · | C:o | · | · | · | · | · | · | · | · |
| `loop.run` | A | A | · | A | · | · | · | · | · | · | · | · |
| `loop.capability.grant` | A | A | · | · | · | · | · | · | · | · | · | · |
| `loop.budget.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

### 3.23 Totals per role (static atoms granted, dynamic families counted once)

| Role | Allow | Conditional | Open | Not granted |
|---|---|---|---|---|
| Owner | 353 | 0 | 3 | 2 |
| Admin | 346 | 0 | 3 | 9 |
| Developer | 97 | 20 | 3 | 238 |
| Developer lead | 174 | 13 | 3 | 168 |
| QA | 100 | 17 | 3 | 238 |
| Product manager | 162 | 12 | 3 | 181 |
| Support agent | 115 | 19 | 3 | 221 |
| Support lead | 173 | 11 | 3 | 171 |
| Viewer | 61 | 1 | 1 | 295 |
| Customer admin | 19 | 17 | 0 | 322 |
| Customer user | 19 | 16 | 0 | 323 |
| Guest | 29 | 2 | 0 | 327 |

---

## 4. Machine-readable seed (YAML)

One block per group. Migrations seed `permission_atoms` and the built-in role templates from these blocks; codegen produces the Go constants (`perm.IssueRead`), the TypeScript union type for the UI, the OpenAPI `x-permission` extension and the i18n key list. The blocks are the **source of truth for flags**; the section 2 tables are generated from the same data.

Grammar:
- `scopes`: letters from W T P I C L N (workspace, team, project, issue_type, customer, label, instance). `conds`: letters o (own_only), c (same_customer), k (status_category_in). `mt`: I internal, C customer, G guest.
- `grants`: space separated tokens, later tokens override earlier ones. `ROLE` = allow, `ROLE~oc` = allow with conditions, `ROLE=O` = open by default (dynamic atoms), `ROLE=D` = deny, `-` = nobody. Macros: `*I` = OW AD DV DL QA PM SA SL VW, `*W` = the same without VW, `*A` = all 12 roles. Role codes: OW AD DV DL QA PM SA SL VW CA CU GU.
- Flags: `dynamic: true` (id is a pattern, section 1.6), `baseline: true`, `instance: true`, `phase: later`. `audit`: none, log, security.

```yaml
catalog_version: 1
role_codes: {OW: owner, AD: admin, DV: developer, DL: developer_lead, QA: qa, PM: product_manager, SA: support_agent, SL: support_lead, VW: viewer, CA: customer_admin, CU: customer_user, GU: guest}
role_member_type: {OW: internal, AD: internal, DV: internal, DL: internal, QA: internal, PM: internal, SA: internal, SL: internal, VW: internal, CA: customer, CU: customer, GU: guest}
role_default_scope: {OW: workspace, AD: workspace, DV: team, DL: team, QA: team, PM: workspace, SA: team, SL: team, VW: workspace, CA: customer, CU: customer, GU: share}
dynamic_families:
  - {id: "workflow.transition.<from>.<to>", regex: '^workflow\.transition\.([0-9a-f-]{36}|\*)\.([0-9a-f-]{36}|\*)$', referent: statuses, default: open_internal, closure: true}
  - {id: "field.<key>.view",  regex: '^field\.([a-z][a-z0-9_]{0,62}|\*)\.view$', referent: field_keys, default: open_internal, closure: true}
  - {id: "field.<key>.edit",  regex: '^field\.([a-z][a-z0-9_]{0,62}|\*)\.edit$', referent: field_keys, default: open_internal, closure: true}
```

#### Seed: issues

```yaml
group: issues
ui_row: "Issues"
atoms:
  - {id: "issue.read", scopes: "WTPICL", conds: "ock", mt: ICG, plan: core, audit: none, grants: "*I CA~c CU~c GU"}
  - {id: "issue.create", scopes: "WTPI", conds: "-", mt: ICG, plan: core, audit: log, grants: "*W CA CU"}
  - {id: "issue.update", scopes: "WTPICL", conds: "ock", mt: ICG, plan: core, audit: log, grants: "*W CA~c CU~o"}
  - {id: "issue.delete", scopes: "WTPI", conds: "ok", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL DV~o QA~o SA~o"}
  - {id: "issue.restore", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.archive", scopes: "WTPI", conds: "ok", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.purge", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "issue.move_team", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.type.change", scopes: "WTPI", conds: "k", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.transition", scopes: "WTPICL", conds: "ok", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.reopen", scopes: "WTPC", conds: "cok", mt: IC, plan: core, audit: log, grants: "*W CA~ck CU~ock"}
  - {id: "issue.assign.self", scopes: "WTP", conds: "k", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.triage", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL SA"}
  - {id: "issue.merge", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD DL SA SL"}
  - {id: "issue.bulk_update", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.relation.manage", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.checklist.manage", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.subscribe", scopes: "WTPIC", conds: "c", mt: ICG, plan: core, audit: none, grants: "*I CA CU GU"}
  - {id: "issue.subscriber.manage", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.share.guest", scopes: "WTPCL", conds: "-", mt: I, plan: guest_access, audit: security, grants: "OW AD DL PM SL"}
  - {id: "issue.visibility.customer.set", scopes: "WTC", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD DL SA SL"}
  - {id: "issue.history.read", scopes: "WTPI", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "issue.description_history.read", scopes: "WTP", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "issue.description_history.restore", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "issue.git_link.read", scopes: "WTP", conds: "-", mt: I, plan: integrations_git, audit: none, grants: "*I"}
  - {id: "issue.git_link.manage", scopes: "WTP", conds: "-", mt: I, plan: integrations_git, audit: log, grants: "*W"}
  - {id: "git.branch.create", scopes: "WTP", conds: "-", mt: I, plan: integrations_git, audit: log, grants: "OW AD DV DL QA"}
  - {id: "issue.template.read", scopes: "WTI", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "issue.template.manage", scopes: "WTI", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL"}
```

#### Seed: comments

```yaml
group: comments
ui_row: "Comments and attachments"
atoms:
  - {id: "comment.read.external", scopes: "WTPICL", conds: "ck", mt: ICG, plan: core, audit: none, grants: "*I CA~c CU~c GU"}
  - {id: "comment.read.internal", scopes: "WTPIL", conds: "k", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "comment.create.external", scopes: "WTPIC", conds: "ck", mt: ICG, plan: core, audit: log, grants: "*W CA~c CU~c GU"}
  - {id: "comment.create.internal", scopes: "WTPI", conds: "k", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "comment.edit", scopes: "WTP", conds: "o", mt: ICG, plan: core, audit: log, grants: "OW AD DV~o DL~o QA~o PM~o SA~o SL DV~o CA~o CU~o GU~o"}
  - {id: "comment.delete", scopes: "WTP", conds: "o", mt: ICG, plan: core, audit: log, grants: "OW AD DL SL DV~o QA~o PM~o SA~o CA~o CU~o GU~o"}
  - {id: "comment.visibility.change", scopes: "WTP", conds: "o", mt: I, plan: core, audit: security, grants: "OW AD DL SL SA~o"}
  - {id: "comment.react", scopes: "WTP", conds: "-", mt: ICG, plan: core, audit: none, grants: "*I CA CU GU"}
  - {id: "comment.thread.resolve", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "comment.inline.create", scopes: "WTP", conds: "k", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "comment.settings.manage", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
```

#### Seed: attachments

```yaml
group: attachments
ui_row: "Comments and attachments"
atoms:
  - {id: "attachment.read", scopes: "WTPICL", conds: "ck", mt: ICG, plan: core, audit: none, grants: "*I CA~c CU~c GU"}
  - {id: "attachment.read.internal", scopes: "WTPI", conds: "k", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "attachment.upload", scopes: "WTPIC", conds: "ck", mt: ICG, plan: core, audit: log, grants: "*W CA~c CU~c"}
  - {id: "attachment.visibility.set", scopes: "WTPI", conds: "o", mt: I, plan: service_desk, audit: log, grants: "*W"}
  - {id: "attachment.delete", scopes: "WTP", conds: "o", mt: ICG, plan: core, audit: log, grants: "OW AD DL SL DV~o QA~o PM~o SA~o CA~o CU~o"}
  - {id: "attachment.limit.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
```

#### Seed: worklogs

```yaml
group: worklogs
ui_row: "Time tracking"
atoms:
  - {id: "worklog.read", scopes: "WTPI", conds: "-", mt: I, plan: time_tracking, audit: none, grants: "*I"}
  - {id: "worklog.read.customer", scopes: "WTPIC", conds: "c", mt: ICG, plan: time_tracking, audit: none, grants: "*I CA~c CU~c"}
  - {id: "worklog.create", scopes: "WTPI", conds: "ok", mt: I, plan: time_tracking, audit: log, grants: "*W"}
  - {id: "worklog.edit", scopes: "WTP", conds: "o", mt: I, plan: time_tracking, audit: log, grants: "OW AD DL PM SL DV~o QA~o SA~o"}
  - {id: "worklog.delete", scopes: "WTP", conds: "o", mt: I, plan: time_tracking, audit: log, grants: "OW AD DL PM SL DV~o QA~o SA~o"}
  - {id: "worklog.visibility.set", scopes: "WTPI", conds: "o", mt: I, plan: time_tracking, audit: log, grants: "OW AD DL PM SL SA"}
```

#### Seed: workflow

```yaml
group: workflow
ui_row: "Workflow and transitions"
atoms:
  - {id: "workflow.read", scopes: "WTI", conds: "-", mt: ICG, plan: core, audit: none, grants: "*I CA CU GU"}
  - {id: "workflow.edit", scopes: "WTI", conds: "-", mt: I, plan: workflow_custom, audit: log, grants: "OW AD DL"}
  - {id: "workflow.publish", scopes: "WT", conds: "-", mt: I, plan: draft_publish, audit: security, grants: "OW AD"}
  - {id: "workflow.transitions.edit", scopes: "WTI", conds: "-", mt: I, plan: workflow_custom, audit: log, grants: "OW AD DL"}
  - {id: "workflow.status.delete", scopes: "WT", conds: "-", mt: I, plan: workflow_custom, audit: security, grants: "OW AD"}
  - {id: "workflow.status.visibility.manage", scopes: "WT", conds: "-", mt: I, plan: workflow_custom, audit: log, grants: "OW AD DL"}
  - {id: "workflow.transition.<from>.<to>", scopes: "WTPI", conds: "ok", mt: I, plan: core, audit: log, grants: "*W=O", dynamic: true}
  - {id: "issue_type.read", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*I CA CU GU"}
  - {id: "issue_type.manage", scopes: "W", conds: "-", mt: I, plan: issue_types_custom, audit: log, grants: "OW AD"}
  - {id: "issue_type.enable", scopes: "WT", conds: "-", mt: I, plan: issue_types_custom, audit: log, grants: "OW AD DL"}
  - {id: "gate.read", scopes: "WTI", conds: "-", mt: I, plan: gates, audit: none, grants: "*I"}
  - {id: "gate.manage", scopes: "WTI", conds: "-", mt: I, plan: gates, audit: log, grants: "OW AD DL"}
  - {id: "gate.override", scopes: "WTP", conds: "-", mt: I, plan: gates, audit: security, grants: "OW AD DL"}
```

#### Seed: fields

```yaml
group: fields
ui_row: "Fields"
atoms:
  - {id: "field.config.read", scopes: "WTI", conds: "-", mt: ICG, plan: core, audit: none, grants: "*I CA CU GU"}
  - {id: "field.definition.read", scopes: "WI", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "field.definition.manage", scopes: "W", conds: "-", mt: I, plan: custom_fields, audit: log, grants: "OW AD"}
  - {id: "field.convert", scopes: "W", conds: "-", mt: I, plan: custom_fields, audit: security, grants: "OW AD"}
  - {id: "field.backfill", scopes: "WT", conds: "-", mt: I, plan: custom_fields, audit: log, grants: "OW AD"}
  - {id: "field.usage.read", scopes: "W", conds: "-", mt: I, plan: custom_fields, audit: none, grants: "OW AD DL PM"}
  - {id: "field.config.edit", scopes: "WTI", conds: "-", mt: I, plan: custom_fields, audit: log, grants: "OW AD"}
  - {id: "field.config.publish", scopes: "W", conds: "-", mt: I, plan: draft_publish, audit: security, grants: "OW AD"}
  - {id: "role_field.manage", scopes: "W", conds: "-", mt: I, plan: custom_fields, audit: log, grants: "OW AD"}
  - {id: "role_field.defaults.manage", scopes: "TP", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "field.<key>.view", scopes: "WTPIC", conds: "c", mt: ICG, plan: core, audit: none, grants: "*I=O CA GU CU", dynamic: true}
  - {id: "field.<key>.edit", scopes: "WTPIC", conds: "ock", mt: ICG, plan: core, audit: log, grants: "*W=O CA~c CU~o", dynamic: true}
```

#### Seed: classification

```yaml
group: classification
ui_row: "Labels, components, versions"
atoms:
  - {id: "label.read", scopes: "WT", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "label.create", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "label.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL"}
  - {id: "label.delete", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "label.assign", scopes: "WTPL", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "label.system.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "component.read", scopes: "WTP", conds: "-", mt: I, plan: versions, audit: none, grants: "*I"}
  - {id: "component.manage", scopes: "WTP", conds: "-", mt: I, plan: versions, audit: log, grants: "OW AD DL PM"}
  - {id: "version.read", scopes: "WTP", conds: "-", mt: IC, plan: versions, audit: none, grants: "*I CA CU"}
  - {id: "version.manage", scopes: "WTP", conds: "-", mt: I, plan: versions, audit: log, grants: "OW AD DL QA PM"}
  - {id: "environment.manage", scopes: "WTI", conds: "-", mt: I, plan: versions, audit: log, grants: "OW AD DL QA"}
```

#### Seed: planning

```yaml
group: planning
ui_row: "Projects and planning"
atoms:
  - {id: "project.read", scopes: "WTP", conds: "-", mt: IG, plan: core, audit: none, grants: "*I GU"}
  - {id: "project.create", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "project.edit", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "OW AD DL PM DV~o QA~o"}
  - {id: "project.delete", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "project.archive", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM"}
  - {id: "project.member.manage", scopes: "WTP", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "project.update.post", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "OW AD DL PM DV~o"}
  - {id: "project.dependency.manage", scopes: "WTP", conds: "-", mt: I, plan: projects_adv, audit: log, grants: "OW AD PM"}
  - {id: "project.resource.manage", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "OW AD DL PM DV~o"}
  - {id: "project.template.manage", scopes: "WT", conds: "-", mt: I, plan: projects_adv, audit: log, grants: "OW AD PM"}
  - {id: "milestone.manage", scopes: "WTP", conds: "o", mt: I, plan: core, audit: log, grants: "OW AD DL PM DV~o"}
  - {id: "cycle.read", scopes: "T", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "cycle.manage", scopes: "T", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "cycle.complete", scopes: "T", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "cycle.capacity.edit", scopes: "T", conds: "o", mt: I, plan: core, audit: log, grants: "OW AD DL PM DV~o QA~o"}
  - {id: "cycle.review.edit", scopes: "T", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "release.read", scopes: "WTP", conds: "-", mt: IG, plan: versions, audit: none, grants: "*I GU"}
  - {id: "release.manage", scopes: "WTP", conds: "-", mt: I, plan: versions, audit: log, grants: "OW AD DL QA PM"}
  - {id: "release.notes.publish", scopes: "WTP", conds: "-", mt: I, plan: versions, audit: security, grants: "OW AD DL PM"}
  - {id: "roadmap.read", scopes: "WTP", conds: "-", mt: IG, plan: roadmap, audit: none, grants: "*I GU"}
  - {id: "roadmap.share.manage", scopes: "W", conds: "-", mt: I, plan: roadmap, audit: security, grants: "OW AD PM"}
  - {id: "roadmap.export", scopes: "W", conds: "-", mt: I, plan: roadmap, audit: log, grants: "*I"}
```

#### Seed: content

```yaml
group: content
ui_row: "Views, dashboards, docs and KB"
atoms:
  - {id: "view.read", scopes: "WTPC", conds: "c", mt: ICG, plan: core, audit: none, grants: "*I CA~c CU~c GU"}
  - {id: "view.create", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "view.share", scopes: "WT", conds: "o", mt: I, plan: core, audit: log, grants: "*W"}
  - {id: "view.share.customer", scopes: "WTC", conds: "-", mt: I, plan: service_desk, audit: security, grants: "OW AD SL"}
  - {id: "view.edit", scopes: "WT", conds: "o", mt: I, plan: core, audit: log, grants: "*W~o OW AD"}
  - {id: "view.delete", scopes: "WT", conds: "o", mt: I, plan: core, audit: log, grants: "*W~o OW AD"}
  - {id: "view.version.restore", scopes: "WT", conds: "o", mt: I, plan: core, audit: log, grants: "*W~o OW AD"}
  - {id: "view.share_link.manage", scopes: "WTC", conds: "o", mt: I, plan: share_links, audit: security, grants: "OW AD DL PM SL"}
  - {id: "view.public_snapshot", scopes: "W", conds: "-", mt: I, plan: public_snapshot, audit: security, grants: "OW AD"}
  - {id: "view.pin", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL"}
  - {id: "view.subscribe", scopes: "WT", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "dashboard.read", scopes: "WTC", conds: "-", mt: IG, plan: dashboards, audit: none, grants: "*I GU"}
  - {id: "dashboard.create", scopes: "W", conds: "-", mt: I, plan: dashboards, audit: log, grants: "*W"}
  - {id: "dashboard.edit", scopes: "WT", conds: "o", mt: I, plan: dashboards, audit: log, grants: "*W~o OW AD"}
  - {id: "dashboard.delete", scopes: "WT", conds: "o", mt: I, plan: dashboards, audit: log, grants: "*W~o OW AD"}
  - {id: "dashboard.share", scopes: "WT", conds: "o", mt: I, plan: dashboards, audit: log, grants: "OW AD PM SL DL DV~o QA~o SA~o"}
  - {id: "dashboard.share_link.manage", scopes: "W", conds: "o", mt: I, plan: dashboards, audit: security, grants: "OW AD PM SL"}
  - {id: "dashboard.schedule.manage", scopes: "W", conds: "o", mt: I, plan: scheduled_reports, audit: log, grants: "OW AD PM SL DL"}
  - {id: "analytics.query", scopes: "WTPC", conds: "c", mt: I, plan: dashboards, audit: none, grants: "*I"}
  - {id: "bi.access.manage", scopes: "W", conds: "-", mt: I, plan: bi_access, audit: security, grants: "OW AD"}
  - {id: "doc.read", scopes: "WTP", conds: "-", mt: IG, plan: documents, audit: none, grants: "*I GU"}
  - {id: "doc.create", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "*W"}
  - {id: "doc.edit", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "*W"}
  - {id: "doc.delete", scopes: "WTP", conds: "o", mt: I, plan: documents, audit: log, grants: "OW AD DL PM DV~o QA~o SA~o SL~o"}
  - {id: "doc.comment", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "*W"}
  - {id: "doc.history.restore", scopes: "WTP", conds: "-", mt: I, plan: documents, audit: log, grants: "*W"}
  - {id: "doc.template.manage", scopes: "WT", conds: "-", mt: I, plan: documents, audit: log, grants: "OW AD DL PM"}
  - {id: "kb.read", scopes: "WC", conds: "c", mt: ICG, plan: kb, audit: none, grants: "*I CA CU GU"}
  - {id: "kb.read.internal", scopes: "W", conds: "-", mt: I, plan: kb, audit: none, grants: "*I"}
  - {id: "kb.author", scopes: "W", conds: "o", mt: I, plan: kb, audit: log, grants: "OW AD DL PM SA SL"}
  - {id: "kb.review", scopes: "W", conds: "-", mt: I, plan: kb, audit: log, grants: "OW AD PM SL"}
  - {id: "kb.publish", scopes: "W", conds: "-", mt: I, plan: kb, audit: log, grants: "OW AD SL"}
  - {id: "kb.delete", scopes: "W", conds: "-", mt: I, plan: kb, audit: log, grants: "OW AD SL"}
  - {id: "kb.category.manage", scopes: "W", conds: "-", mt: I, plan: kb, audit: log, grants: "OW AD SL"}
  - {id: "kb.feedback.create", scopes: "W", conds: "-", mt: ICG, plan: kb, audit: none, grants: "*I CA CU GU"}
  - {id: "kb.feedback.read", scopes: "W", conds: "-", mt: I, plan: kb, audit: none, grants: "OW AD PM SA SL"}
  - {id: "kb.public_site.manage", scopes: "W", conds: "-", mt: I, plan: kb_public, audit: security, grants: "OW AD"}
```

#### Seed: servicedesk

```yaml
group: servicedesk
ui_row: "Customers and service desk"
atoms:
  - {id: "customer.read", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: none, grants: "*I"}
  - {id: "customer.org.read", scopes: "C", conds: "c", mt: C, plan: customers, audit: none, grants: "CA~c CU~c"}
  - {id: "customer.create", scopes: "W", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SA SL"}
  - {id: "customer.edit", scopes: "WC", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SL"}
  - {id: "customer.delete", scopes: "WC", conds: "-", mt: I, plan: customers, audit: security, grants: "OW AD SL"}
  - {id: "customer.merge", scopes: "WC", conds: "-", mt: I, plan: customers, audit: security, grants: "OW AD SL"}
  - {id: "customer.financial.read", scopes: "WC", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SL"}
  - {id: "customer.financial.edit", scopes: "WC", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SL"}
  - {id: "customer.contact.manage", scopes: "WC", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SA SL"}
  - {id: "customer.note.manage", scopes: "WC", conds: "o", mt: I, plan: customers, audit: log, grants: "OW AD PM SA SL"}
  - {id: "customer.visibility.manage", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: security, grants: "OW AD SL"}
  - {id: "customer.tier.manage", scopes: "W", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SL"}
  - {id: "customer.health.manage", scopes: "W", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD SL"}
  - {id: "customer.domain.manage", scopes: "WC", conds: "-", mt: I, plan: customers, audit: security, grants: "OW AD"}
  - {id: "customer.import", scopes: "W", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD SL"}
  - {id: "customer.org.member.manage", scopes: "C", conds: "c", mt: IC, plan: customers, audit: security, grants: "OW AD CA~c"}
  - {id: "customer_request.read", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: none, grants: "*I"}
  - {id: "customer_request.create", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: log, grants: "*W"}
  - {id: "customer_request.edit", scopes: "WTC", conds: "o", mt: I, plan: customers, audit: log, grants: "OW AD PM SL DV~o DL~o QA~o SA~o"}
  - {id: "customer_request.delete", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: log, grants: "OW AD PM SL"}
  - {id: "customer_request.link", scopes: "WTC", conds: "-", mt: I, plan: customers, audit: log, grants: "*W"}
  - {id: "servicedesk.read", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: none, grants: "OW AD DL PM SA SL VW"}
  - {id: "servicedesk.queue.claim", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SA SL"}
  - {id: "servicedesk.queue.manage", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SL"}
  - {id: "servicedesk.presence", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: none, grants: "OW AD DL SA SL"}
  - {id: "sla.read", scopes: "WTI", conds: "-", mt: I, plan: sla, audit: none, grants: "*I"}
  - {id: "sla.policy.manage", scopes: "WTI", conds: "-", mt: I, plan: sla, audit: log, grants: "OW AD SL"}
  - {id: "sla.calendar.manage", scopes: "WTC", conds: "-", mt: I, plan: sla, audit: log, grants: "OW AD SL"}
  - {id: "sla.escalation.manage", scopes: "WT", conds: "-", mt: I, plan: sla, audit: log, grants: "OW AD SL"}
  - {id: "sla.override", scopes: "WTC", conds: "-", mt: I, plan: sla, audit: security, grants: "OW AD DL SA SL"}
  - {id: "sla.recalculate", scopes: "WT", conds: "-", mt: I, plan: sla, audit: security, grants: "OW AD SL"}
  - {id: "sla.report.read", scopes: "WT", conds: "-", mt: I, plan: sla, audit: none, grants: "OW AD DL PM SL VW"}
  - {id: "macro.read", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: none, grants: "OW AD DL PM SA SL"}
  - {id: "macro.run", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SA SL"}
  - {id: "macro.manage", scopes: "WT", conds: "o", mt: I, plan: service_desk, audit: log, grants: "OW AD SL SA~o"}
  - {id: "canned.read", scopes: "WT", conds: "-", mt: I, plan: canned, audit: none, grants: "*W"}
  - {id: "canned.manage", scopes: "WT", conds: "o", mt: I, plan: canned, audit: log, grants: "OW AD SL SA~o"}
  - {id: "csat.read", scopes: "WT", conds: "o", mt: I, plan: csat, audit: none, grants: "OW AD DL PM SL VW SA~o"}
  - {id: "csat.manage", scopes: "WT", conds: "-", mt: I, plan: csat, audit: log, grants: "OW AD SL"}
  - {id: "csat.respond", scopes: "WC", conds: "c", mt: C, plan: csat, audit: log, grants: "CA~c CU~c"}
```

#### Seed: notifications

```yaml
group: notifications
ui_row: "Notifications"
atoms:
  - {id: "notification.defaults.manage", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "notification.override.user", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "notification.lock.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "me.profile.edit", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.prefs.edit", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.notifications.manage", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.favorites.manage", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.drafts.manage", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.sessions.manage", scopes: "W", conds: "-", mt: ICG, plan: core, audit: log, grants: "*A", baseline: true}
  - {id: "me.permissions.read", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A", baseline: true}
  - {id: "me.layout.edit", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
```

#### Seed: automation

```yaml
group: automation
ui_row: "Automation"
atoms:
  - {id: "rule.read", scopes: "WTPI", conds: "-", mt: I, plan: rules, audit: none, grants: "OW AD DL PM SL"}
  - {id: "rule.create", scopes: "WTPI", conds: "-", mt: I, plan: rules, audit: log, grants: "OW AD DL PM SL"}
  - {id: "rule.edit", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: log, grants: "OW AD DL~o PM~o SL~o"}
  - {id: "rule.delete", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: log, grants: "OW AD DL~o PM~o SL~o"}
  - {id: "rule.publish", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: log, grants: "OW AD DL~o SL~o"}
  - {id: "rule.enable", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: log, grants: "OW AD DL~o PM~o SL~o"}
  - {id: "rule.test", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: none, grants: "OW AD DL PM SL"}
  - {id: "rule.test.live", scopes: "WTPI", conds: "o", mt: I, plan: rules, audit: security, grants: "OW AD"}
  - {id: "rule.run.read", scopes: "WTPI", conds: "-", mt: I, plan: rules, audit: none, grants: "OW AD DL PM SL"}
  - {id: "rule.usage.read", scopes: "W", conds: "-", mt: I, plan: rules, audit: none, grants: "OW AD"}
  - {id: "rule.template.use", scopes: "W", conds: "-", mt: I, plan: rules, audit: log, grants: "OW AD DL PM SL"}
  - {id: "rule.order.manage", scopes: "WT", conds: "-", mt: I, plan: rules, audit: log, grants: "OW AD"}
  - {id: "rule.runas.system", scopes: "W", conds: "-", mt: I, plan: rules, audit: security, grants: "OW AD"}
  - {id: "rule.runas.restricted", scopes: "WT", conds: "-", mt: I, plan: rules, audit: security, grants: "OW AD DL SL"}
  - {id: "rule.limit.raise", scopes: "W", conds: "-", mt: I, plan: rules, audit: security, grants: "OW"}
  - {id: "rule.webhook_in.manage", scopes: "W", conds: "-", mt: I, plan: rules, audit: security, grants: "OW AD"}
  - {id: "channel_route.manage", scopes: "WTP", conds: "-", mt: I, plan: chat_integrations, audit: log, grants: "OW AD DL SL"}
```

#### Seed: integrations

```yaml
group: integrations
ui_row: "Integrations and API"
atoms:
  - {id: "integration.read", scopes: "WT", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD DL"}
  - {id: "integration.git.manage", scopes: "WT", conds: "-", mt: I, plan: integrations_git, audit: security, grants: "OW AD"}
  - {id: "integration.slack.manage", scopes: "WT", conds: "-", mt: I, plan: chat_integrations, audit: security, grants: "OW AD"}
  - {id: "integration.teams.manage", scopes: "WT", conds: "-", mt: I, plan: chat_integrations, audit: security, grants: "OW AD"}
  - {id: "integration.email.manage", scopes: "W", conds: "-", mt: I, plan: email_channel, audit: security, grants: "OW AD"}
  - {id: "integration.credentials.rotate", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "integration.account.link", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "*I"}
  - {id: "email.address.manage", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: log, grants: "OW AD SL"}
  - {id: "email.domain.verify", scopes: "W", conds: "-", mt: I, plan: email_channel, audit: security, grants: "OW AD"}
  - {id: "email.template.manage", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: log, grants: "OW AD SL"}
  - {id: "email.suppression.manage", scopes: "W", conds: "-", mt: I, plan: email_channel, audit: log, grants: "OW AD SL"}
  - {id: "webhook.read", scopes: "WT", conds: "-", mt: I, plan: webhooks, audit: none, grants: "OW AD"}
  - {id: "webhook.manage", scopes: "WT", conds: "-", mt: I, plan: webhooks, audit: log, grants: "OW AD"}
  - {id: "webhook.secret.rotate", scopes: "WT", conds: "-", mt: I, plan: webhooks, audit: security, grants: "OW AD"}
  - {id: "webhook.redeliver", scopes: "WT", conds: "-", mt: I, plan: webhooks, audit: log, grants: "OW AD"}
  - {id: "webhook.internal.enable", scopes: "WT", conds: "-", mt: I, plan: webhooks, audit: security, grants: "OW AD"}
  - {id: "apikey.personal.manage", scopes: "W", conds: "-", mt: I, plan: api, audit: log, grants: "*I"}
  - {id: "apikey.workspace.manage", scopes: "W", conds: "-", mt: I, plan: api, audit: security, grants: "OW AD"}
  - {id: "apikey.read.all", scopes: "W", conds: "-", mt: I, plan: api, audit: log, grants: "OW AD"}
  - {id: "apikey.revoke.any", scopes: "W", conds: "-", mt: I, plan: api, audit: security, grants: "OW AD"}
  - {id: "oauth_app.read", scopes: "W", conds: "-", mt: I, plan: oauth_apps, audit: none, grants: "OW AD"}
  - {id: "oauth_app.manage", scopes: "W", conds: "-", mt: I, plan: oauth_apps, audit: security, grants: "OW AD"}
  - {id: "oauth_app.approve", scopes: "W", conds: "-", mt: I, plan: oauth_apps, audit: security, grants: "OW AD"}
  - {id: "oauth_grant.revoke", scopes: "W", conds: "-", mt: I, plan: oauth_apps, audit: security, grants: "OW AD"}
  - {id: "oauth.authorize", scopes: "W", conds: "-", mt: I, plan: oauth_apps, audit: log, grants: "*W"}
  - {id: "mcp.use", scopes: "W", conds: "-", mt: I, plan: mcp, audit: log, grants: "*I"}
  - {id: "mcp.manage", scopes: "W", conds: "-", mt: I, plan: mcp, audit: security, grants: "OW AD"}
  - {id: "api.usage.read", scopes: "W", conds: "-", mt: I, plan: api, audit: none, grants: "OW AD"}
  - {id: "api.explorer.use", scopes: "W", conds: "-", mt: I, plan: api, audit: none, grants: "OW AD DV DL QA"}
```

#### Seed: data

```yaml
group: data
ui_row: "Data"
atoms:
  - {id: "import.create", scopes: "WT", conds: "-", mt: I, plan: import, audit: security, grants: "OW AD"}
  - {id: "import.read", scopes: "W", conds: "-", mt: I, plan: import, audit: none, grants: "OW AD"}
  - {id: "import.rollback", scopes: "W", conds: "-", mt: I, plan: import, audit: security, grants: "OW AD"}
  - {id: "import.bypass_gates", scopes: "W", conds: "-", mt: I, plan: import, audit: security, grants: "OW AD"}
  - {id: "sync.connector.read", scopes: "W", conds: "-", mt: I, plan: sync_connectors, audit: none, grants: "OW AD"}
  - {id: "sync.connector.manage", scopes: "WT", conds: "-", mt: I, plan: sync_connectors, audit: security, grants: "OW AD"}
  - {id: "sync.conflict.resolve", scopes: "WT", conds: "-", mt: I, plan: sync_connectors, audit: log, grants: "OW AD DL"}
  - {id: "sync.unlink", scopes: "WT", conds: "-", mt: I, plan: sync_connectors, audit: log, grants: "OW AD DL"}
  - {id: "export.view", scopes: "WT", conds: "-", mt: I, plan: export, audit: log, grants: "OW AD DL PM SL VW"}
  - {id: "export.workspace", scopes: "W", conds: "-", mt: I, plan: export_full, audit: security, grants: "OW AD"}
  - {id: "export.compat", scopes: "W", conds: "-", mt: I, plan: export, audit: log, grants: "OW AD"}
  - {id: "export.scheduled.manage", scopes: "WT", conds: "-", mt: I, plan: scheduled_reports, audit: security, grants: "OW AD"}
  - {id: "export.customer_data", scopes: "WC", conds: "-", mt: I, plan: export, audit: security, grants: "OW AD"}
  - {id: "export.download", scopes: "W", conds: "o", mt: I, plan: export, audit: log, grants: "*W~o VW~o OW AD"}
  - {id: "audit.read", scopes: "WTP", conds: "-", mt: I, plan: audit_log, audit: log, grants: "OW AD"}
  - {id: "audit.entity.read", scopes: "WTP", conds: "-", mt: I, plan: audit_log, audit: log, grants: "OW AD DL"}
  - {id: "audit.export", scopes: "W", conds: "-", mt: I, plan: audit_log, audit: security, grants: "OW AD"}
  - {id: "audit.verify", scopes: "W", conds: "-", mt: I, plan: audit_log, audit: log, grants: "OW AD"}
  - {id: "audit.siem.manage", scopes: "W", conds: "-", mt: I, plan: audit_siem, audit: security, grants: "OW AD"}
  - {id: "retention.read", scopes: "W", conds: "-", mt: I, plan: retention, audit: none, grants: "OW AD"}
  - {id: "retention.manage", scopes: "WT", conds: "-", mt: I, plan: retention, audit: security, grants: "OW AD"}
```

#### Seed: i18n

```yaml
group: i18n
ui_row: "Language and translation"
atoms:
  - {id: "translation.use", scopes: "WC", conds: "-", mt: ICG, plan: translation, audit: none, grants: "*I CA CU GU"}
  - {id: "translation.reply_preview", scopes: "WT", conds: "-", mt: I, plan: translation, audit: none, grants: "OW AD SA SL"}
  - {id: "translation.provider.manage", scopes: "W", conds: "-", mt: I, plan: translation, audit: security, grants: "OW AD"}
  - {id: "translation.glossary.read", scopes: "WTC", conds: "-", mt: I, plan: translation, audit: none, grants: "OW AD DL PM SA SL"}
  - {id: "translation.glossary.manage", scopes: "WTC", conds: "-", mt: I, plan: translation, audit: log, grants: "OW AD SL"}
  - {id: "translation.usage.read", scopes: "W", conds: "-", mt: I, plan: translation, audit: none, grants: "OW AD"}
```

#### Seed: workspace

```yaml
group: workspace
ui_row: "Admin"
atoms:
  - {id: "workspace.read", scopes: "W", conds: "-", mt: ICG, plan: core, audit: none, grants: "*A"}
  - {id: "workspace.settings.edit", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "workspace.terminology.manage", scopes: "W", conds: "-", mt: I, plan: terminology, audit: log, grants: "OW AD"}
  - {id: "workspace.branding.manage", scopes: "W", conds: "-", mt: I, plan: custom_branding, audit: log, grants: "OW AD"}
  - {id: "workspace.domain.manage", scopes: "W", conds: "-", mt: I, plan: custom_domain, audit: security, grants: "OW AD"}
  - {id: "workspace.regional.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "workspace.delete", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW"}
  - {id: "workspace.owner.transfer", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW"}
  - {id: "blueprint.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD"}
  - {id: "blueprint.apply", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "blueprint.manage", scopes: "WT", conds: "-", mt: I, plan: blueprint_custom, audit: log, grants: "OW AD"}
  - {id: "blueprint.export", scopes: "W", conds: "-", mt: I, plan: blueprint_share, audit: log, grants: "OW AD"}
  - {id: "blueprint.import", scopes: "W", conds: "-", mt: I, plan: blueprint_share, audit: security, grants: "OW AD"}
  - {id: "config.version.read", scopes: "W", conds: "-", mt: I, plan: draft_publish, audit: none, grants: "OW AD"}
  - {id: "config.version.restore", scopes: "W", conds: "-", mt: I, plan: draft_publish, audit: security, grants: "OW AD"}
  - {id: "config.export", scopes: "W", conds: "-", mt: I, plan: config_as_code, audit: security, grants: "OW AD"}
  - {id: "config.import", scopes: "W", conds: "-", mt: I, plan: config_as_code, audit: security, grants: "OW AD"}
  - {id: "team.read", scopes: "WT", conds: "-", mt: IG, plan: core, audit: none, grants: "*I GU"}
  - {id: "team.create", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "team.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "team.key.change", scopes: "WT", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "team.archive", scopes: "WT", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "team.reparent", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "team.private.view_all", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "team.member.manage", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL"}
  - {id: "team.settings.read", scopes: "WT", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD DL PM SL"}
  - {id: "team.settings.workflow.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL"}
  - {id: "team.settings.cycles.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM DL"}
  - {id: "team.settings.triage.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM"}
  - {id: "team.settings.estimates.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD PM DL"}
  - {id: "team.settings.servicedesk.edit", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SL"}
  - {id: "team.settings.defaults.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL PM SL"}
  - {id: "team.settings.git.edit", scopes: "WT", conds: "-", mt: I, plan: integrations_git, audit: log, grants: "OW AD DL"}
  - {id: "team.settings.collaboration.edit", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DL SL"}
```

#### Seed: access

```yaml
group: access
ui_row: "Admin"
atoms:
  - {id: "member.read", scopes: "WTP", conds: "-", mt: I, plan: core, audit: none, grants: "*I"}
  - {id: "member.invite", scopes: "WT", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "member.invite.guest", scopes: "WTPC", conds: "-", mt: I, plan: guest_access, audit: security, grants: "OW AD DL PM"}
  - {id: "member.invite.customer", scopes: "WC", conds: "-", mt: I, plan: customers, audit: security, grants: "OW AD SL SA"}
  - {id: "invitation.manage", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
  - {id: "member.suspend", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "member.remove", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "member.role.assign", scopes: "WTPC", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "member.admin.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW"}
  - {id: "member.owner.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW"}
  - {id: "group.read", scopes: "W", conds: "-", mt: I, plan: groups, audit: none, grants: "OW AD DL PM SL"}
  - {id: "group.manage", scopes: "W", conds: "-", mt: I, plan: groups, audit: security, grants: "OW AD"}
  - {id: "role.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD"}
  - {id: "role.manage", scopes: "W", conds: "-", mt: I, plan: custom_roles, audit: security, grants: "OW AD"}
  - {id: "role.override.manage", scopes: "WTP", conds: "-", mt: I, plan: custom_roles, audit: security, grants: "OW AD"}
  - {id: "role.publish", scopes: "W", conds: "-", mt: I, plan: custom_roles, audit: security, grants: "OW AD"}
  - {id: "role.import_export", scopes: "W", conds: "-", mt: I, plan: custom_roles, audit: security, grants: "OW AD"}
  - {id: "realm.read", scopes: "W", conds: "-", mt: I, plan: auth_realms, audit: none, grants: "OW AD"}
  - {id: "realm.manage", scopes: "W", conds: "-", mt: I, plan: auth_realms, audit: security, grants: "OW AD"}
  - {id: "realm.test", scopes: "W", conds: "-", mt: I, plan: auth_realms, audit: log, grants: "OW AD"}
  - {id: "scim.manage", scopes: "W", conds: "-", mt: I, plan: scim, audit: security, grants: "OW AD"}
  - {id: "security_policy.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD"}
  - {id: "security_policy.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "access.request.create", scopes: "WTP", conds: "-", mt: I, plan: access_tools, audit: log, grants: "*I"}
  - {id: "access.request.read", scopes: "WT", conds: "-", mt: I, plan: access_tools, audit: log, grants: "OW AD DL"}
  - {id: "access.request.review", scopes: "WT", conds: "-", mt: I, plan: access_tools, audit: security, grants: "OW AD DL"}
  - {id: "elevation.grant", scopes: "WTP", conds: "-", mt: I, plan: access_tools, audit: security, grants: "OW AD"}
  - {id: "elevation.revoke", scopes: "WTP", conds: "-", mt: I, plan: access_tools, audit: security, grants: "OW AD"}
  - {id: "elevation.read", scopes: "W", conds: "-", mt: I, plan: access_tools, audit: log, grants: "OW AD"}
  - {id: "view_as.use", scopes: "W", conds: "-", mt: I, plan: access_tools, audit: security, grants: "OW AD"}
  - {id: "authz.explain.any", scopes: "W", conds: "-", mt: I, plan: access_tools, audit: security, grants: "OW AD"}
  - {id: "access_review.read", scopes: "W", conds: "-", mt: I, plan: access_reviews, audit: log, grants: "OW AD"}
  - {id: "access_review.manage", scopes: "W", conds: "-", mt: I, plan: access_reviews, audit: security, grants: "OW AD"}
  - {id: "access_review.export", scopes: "W", conds: "-", mt: I, plan: access_reviews, audit: security, grants: "OW AD"}
```

#### Seed: billing

```yaml
group: billing
ui_row: "Billing"
atoms:
  - {id: "billing.read", scopes: "W", conds: "-", mt: I, plan: billing, audit: log, grants: "OW"}
  - {id: "billing.manage", scopes: "W", conds: "-", mt: I, plan: billing, audit: security, grants: "OW"}
  - {id: "plan.usage.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD"}
  - {id: "instance.console.access", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.workspace.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.settings.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.plan.assign", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.license.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.health.read", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: none, grants: "-", instance: true}
  - {id: "instance.user.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.audit.read", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
```

#### Seed: search

```yaml
group: search
ui_row: "Search and AI"
atoms:
  - {id: "search.use", scopes: "WC", conds: "c", mt: ICG, plan: core, audit: none, grants: "*I CA~c CU~c GU"}
  - {id: "search.semantic", scopes: "W", conds: "-", mt: I, plan: ai, audit: none, grants: "*I"}
  - {id: "search.attachments", scopes: "W", conds: "-", mt: I, plan: search_attachments, audit: none, grants: "*I"}
  - {id: "search.reindex", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
```

#### Seed: ai

```yaml
group: ai
ui_row: "Search and AI"
atoms:
  - {id: "ai.use", scopes: "WT", conds: "-", mt: I, plan: ai, audit: log, grants: "OW AD DV DL QA PM SA SL", phase: later}
  - {id: "ai.triage.suggest", scopes: "WT", conds: "-", mt: I, plan: ai, audit: log, grants: "OW AD DL PM SA SL", phase: later}
  - {id: "ai.reply.draft", scopes: "WT", conds: "-", mt: I, plan: ai, audit: log, grants: "OW AD SA SL", phase: later}
  - {id: "ai.duplicate.detect", scopes: "W", conds: "-", mt: I, plan: ai, audit: none, grants: "*W", phase: later}
  - {id: "ai.provider.manage", scopes: "W", conds: "-", mt: I, plan: ai, audit: security, grants: "OW AD", phase: later}
  - {id: "ai.usage.read", scopes: "W", conds: "-", mt: I, plan: ai, audit: none, grants: "OW AD", phase: later}
  - {id: "agent.assign", scopes: "WTP", conds: "-", mt: I, plan: ai_agents, audit: log, grants: "*W", phase: later}
  - {id: "loop.read", scopes: "WT", conds: "-", mt: I, plan: loops, audit: none, grants: "OW AD DL PM", phase: later}
  - {id: "loop.manage", scopes: "WT", conds: "o", mt: I, plan: loops, audit: log, grants: "OW AD DL~o", phase: later}
  - {id: "loop.run", scopes: "WT", conds: "-", mt: I, plan: loops, audit: log, grants: "OW AD DL", phase: later}
  - {id: "loop.capability.grant", scopes: "WT", conds: "-", mt: I, plan: loops, audit: security, grants: "OW AD", phase: later}
  - {id: "loop.budget.manage", scopes: "WT", conds: "-", mt: I, plan: loops, audit: security, grants: "OW AD", phase: later}
```

#### Seed: requires

```yaml
requires:
  "issue.create": ["issue.read"]
  "issue.update": ["issue.read"]
  "issue.delete": ["issue.read"]
  "issue.archive": ["issue.read"]
  "issue.restore": ["issue.read"]
  "issue.move_team": ["issue.update"]
  "issue.type.change": ["issue.update"]
  "issue.transition": ["issue.read"]
  "issue.reopen": ["issue.read"]
  "issue.assign.self": ["issue.read"]
  "issue.triage": ["issue.transition"]
  "issue.merge": ["issue.update"]
  "issue.bulk_update": ["issue.update"]
  "issue.relation.manage": ["issue.update"]
  "issue.checklist.manage": ["issue.update"]
  "issue.share.guest": ["issue.read"]
  "issue.visibility.customer.set": ["issue.update"]
  "issue.git_link.manage": ["issue.git_link.read"]
  "git.branch.create": ["issue.git_link.read"]
  "comment.create.external": ["comment.read.external"]
  "comment.create.internal": ["comment.read.internal"]
  "comment.edit": ["comment.read.external"]
  "comment.delete": ["comment.read.external"]
  "comment.visibility.change": ["comment.read.internal"]
  "comment.thread.resolve": ["comment.read.external"]
  "comment.inline.create": ["comment.read.internal"]
  "attachment.upload": ["attachment.read"]
  "attachment.visibility.set": ["attachment.read.internal"]
  "attachment.delete": ["attachment.read"]
  "worklog.create": ["worklog.read"]
  "worklog.edit": ["worklog.read"]
  "worklog.delete": ["worklog.read"]
  "worklog.visibility.set": ["worklog.read"]
  "workflow.edit": ["workflow.read"]
  "workflow.publish": ["workflow.edit"]
  "workflow.transitions.edit": ["workflow.edit"]
  "workflow.status.delete": ["workflow.edit"]
  "gate.manage": ["gate.read"]
  "gate.override": ["gate.read"]
  "field.config.edit": ["field.config.read"]
  "field.config.publish": ["field.config.edit"]
  "field.definition.manage": ["field.definition.read"]
  "field.convert": ["field.definition.manage"]
  "field.backfill": ["field.definition.manage"]
  "label.edit": ["label.read"]
  "label.delete": ["label.read"]
  "label.assign": ["label.read"]
  "component.manage": ["component.read"]
  "version.manage": ["version.read"]
  "project.edit": ["project.read"]
  "project.delete": ["project.read"]
  "milestone.manage": ["project.read"]
  "cycle.manage": ["cycle.read"]
  "cycle.complete": ["cycle.read"]
  "release.manage": ["release.read"]
  "release.notes.publish": ["release.read"]
  "roadmap.share.manage": ["roadmap.read"]
  "view.share": ["view.read"]
  "view.edit": ["view.read"]
  "dashboard.edit": ["dashboard.read"]
  "dashboard.share": ["dashboard.read"]
  "analytics.query": ["dashboard.read"]
  "doc.edit": ["doc.read"]
  "doc.comment": ["doc.read"]
  "kb.author": ["kb.read.internal"]
  "kb.publish": ["kb.read.internal"]
  "customer.edit": ["customer.read"]
  "customer.financial.read": ["customer.read"]
  "customer.merge": ["customer.read"]
  "customer_request.create": ["customer_request.read"]
  "servicedesk.queue.claim": ["servicedesk.read"]
  "sla.override": ["sla.read"]
  "sla.policy.manage": ["sla.read"]
  "macro.run": ["macro.read"]
  "canned.manage": ["canned.read"]
  "csat.manage": ["csat.read"]
  "rule.edit": ["rule.read"]
  "rule.publish": ["rule.edit"]
  "rule.test.live": ["rule.test"]
  "webhook.manage": ["webhook.read"]
  "webhook.internal.enable": ["webhook.manage"]
  "oauth_app.manage": ["oauth_app.read"]
  "sync.connector.manage": ["sync.connector.read"]
  "import.rollback": ["import.read"]
  "export.customer_data": ["export.view"]
  "audit.export": ["audit.read"]
  "retention.manage": ["retention.read"]
  "role.manage": ["role.read"]
  "role.publish": ["role.manage"]
  "role.override.manage": ["role.manage"]
  "group.manage": ["group.read"]
  "realm.manage": ["realm.read"]
  "security_policy.manage": ["security_policy.read"]
  "team.edit": ["team.read"]
  "team.settings.workflow.edit": ["team.settings.read"]
  "access.request.review": ["access.request.read"]
  "access_review.manage": ["access_review.read"]
  "blueprint.apply": ["blueprint.read"]
  "config.version.restore": ["config.version.read"]
  "translation.glossary.manage": ["translation.glossary.read"]
  "billing.manage": ["billing.read"]
```

#### Seed: blueprint scoped overrides (examples shipped with the Support blueprint)
```yaml
blueprint_overrides:
  support:
    - {role: SL, atom: "field.resolution_notes.edit", effect: allow, scope: {type: issue_type, key: support_request}, note: "closes the field for other roles on Support Request (D-perm-2 closure)"}
    - {role: DV, atom: "workflow.transition.<uat>.<in_progress>", effect: deny, scope: {type: team, key: support}, note: "example from admin-access.md; shipped disabled, shown as suggestion"}
```
Only the first override is active in the shipped blueprint; the second is a documentation example and is marked `enabled: false` in the seed loader.

---

## 5. UI matrix grouping (for `ui/admin-access.md` section 3)

The roles matrix in `ui/admin-access.md` lists 11 row groups. The catalogue has more atoms than fit that list, so rows are refined into the following **17 row groups** (the original 11 names are kept or split; Admin and Billing absorb the rest). The 8 instance atoms sit in the Billing group for generation only and are hidden from the workspace matrix. Each row group expands to **sub-rows by resource** (first segment of the atom id) and each sub-row to atoms. Request to `ui/admin-access.md`: replace the list in section 3 with this table.

| # | UI row group | Catalogue groups it contains | Atoms |
|---|---|---|---|
| 1 | Issues | `issues` | 29 |
| 2 | Comments and attachments | `comments`, `attachments` | 17 |
| 3 | Time tracking | `worklogs` | 6 |
| 4 | Workflow and transitions | `workflow` | 13 |
| 5 | Fields | `fields` | 12 |
| 6 | Labels, components, releases | `classification` | 11 |
| 7 | Projects and planning | `planning` | 22 |
| 8 | Views, dashboards, docs and KB | `content` | 37 |
| 9 | Customers and service desk | `servicedesk` | 40 |
| 10 | Notifications | `notifications` | 11 |
| 11 | Automation | `automation` | 17 |
| 12 | Integrations and API | `integrations` | 29 |
| 13 | Data | `data` | 21 |
| 14 | Language and translation | `i18n` | 6 |
| 15 | Admin | `workspace`, `access` | 68 |
| 16 | Billing | `billing` | 11 |
| 17 | Search and AI | `search`, `ai` | 16 |

Sub-rows and their atoms (action = atom id without the resource prefix):

#### Issues

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `issue` | `read`, `create`, `update`, `delete`, `restore`, `archive`, `purge`, `move_team`, `type.change`, `transition`, `reopen`, `assign.self`, `triage`, `merge`, `bulk_update`, `relation.manage`, `checklist.manage`, `subscribe`, `subscriber.manage`, `share.guest`, `visibility.customer.set`, `history.read`, `description_history.read`, `description_history.restore`, `git_link.read`, `git_link.manage`, `template.read`, `template.manage` |
| `git` | `branch.create` |

#### Comments and attachments

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `comment` | `read.external`, `read.internal`, `create.external`, `create.internal`, `edit`, `delete`, `visibility.change`, `react`, `thread.resolve`, `inline.create`, `settings.manage` |
| `attachment` | `read`, `read.internal`, `upload`, `visibility.set`, `delete`, `limit.manage` |

#### Time tracking

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `worklog` | `read`, `read.customer`, `create`, `edit`, `delete`, `visibility.set` |

#### Workflow and transitions

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `workflow` | `read`, `edit`, `publish`, `transitions.edit`, `status.delete`, `status.visibility.manage`, `transition.<from>.<to>` |
| `issue_type` | `read`, `manage`, `enable` |
| `gate` | `read`, `manage`, `override` |

#### Fields

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `field` | `config.read`, `definition.read`, `definition.manage`, `convert`, `backfill`, `usage.read`, `config.edit`, `config.publish`, `<key>.view`, `<key>.edit` |
| `role_field` | `manage`, `defaults.manage` |

#### Labels, components, releases

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `label` | `read`, `create`, `edit`, `delete`, `assign`, `system.manage` |
| `component` | `read`, `manage` |
| `version` | `read`, `manage` |
| `environment` | `manage` |

#### Projects and planning

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `project` | `read`, `create`, `edit`, `delete`, `archive`, `member.manage`, `update.post`, `dependency.manage`, `resource.manage`, `template.manage` |
| `milestone` | `manage` |
| `cycle` | `read`, `manage`, `complete`, `capacity.edit`, `review.edit` |
| `release` | `read`, `manage`, `notes.publish` |
| `roadmap` | `read`, `share.manage`, `export` |

#### Views, dashboards, docs and KB

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `view` | `read`, `create`, `share`, `share.customer`, `edit`, `delete`, `version.restore`, `share_link.manage`, `public_snapshot`, `pin`, `subscribe` |
| `dashboard` | `read`, `create`, `edit`, `delete`, `share`, `share_link.manage`, `schedule.manage` |
| `analytics` | `query` |
| `bi` | `access.manage` |
| `doc` | `read`, `create`, `edit`, `delete`, `comment`, `history.restore`, `template.manage` |
| `kb` | `read`, `read.internal`, `author`, `review`, `publish`, `delete`, `category.manage`, `feedback.create`, `feedback.read`, `public_site.manage` |

#### Customers and service desk

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `customer` | `read`, `org.read`, `create`, `edit`, `delete`, `merge`, `financial.read`, `financial.edit`, `contact.manage`, `note.manage`, `visibility.manage`, `tier.manage`, `health.manage`, `domain.manage`, `import`, `org.member.manage` |
| `customer_request` | `read`, `create`, `edit`, `delete`, `link` |
| `servicedesk` | `read`, `queue.claim`, `queue.manage`, `presence` |
| `sla` | `read`, `policy.manage`, `calendar.manage`, `escalation.manage`, `override`, `recalculate`, `report.read` |
| `macro` | `read`, `run`, `manage` |
| `canned` | `read`, `manage` |
| `csat` | `read`, `manage`, `respond` |

#### Notifications

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `notification` | `defaults.manage`, `override.user`, `lock.manage` |
| `me` | `profile.edit`, `prefs.edit`, `notifications.manage`, `favorites.manage`, `drafts.manage`, `sessions.manage`, `permissions.read`, `layout.edit` |

#### Automation

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `rule` | `read`, `create`, `edit`, `delete`, `publish`, `enable`, `test`, `test.live`, `run.read`, `usage.read`, `template.use`, `order.manage`, `runas.system`, `runas.restricted`, `limit.raise`, `webhook_in.manage` |
| `channel_route` | `manage` |

#### Integrations and API

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `integration` | `read`, `git.manage`, `slack.manage`, `teams.manage`, `email.manage`, `credentials.rotate`, `account.link` |
| `email` | `address.manage`, `domain.verify`, `template.manage`, `suppression.manage` |
| `webhook` | `read`, `manage`, `secret.rotate`, `redeliver`, `internal.enable` |
| `apikey` | `personal.manage`, `workspace.manage`, `read.all`, `revoke.any` |
| `oauth_app` | `read`, `manage`, `approve` |
| `oauth_grant` | `revoke` |
| `oauth` | `authorize` |
| `mcp` | `use`, `manage` |
| `api` | `usage.read`, `explorer.use` |

#### Data

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `import` | `create`, `read`, `rollback`, `bypass_gates` |
| `sync` | `connector.read`, `connector.manage`, `conflict.resolve`, `unlink` |
| `export` | `view`, `workspace`, `compat`, `scheduled.manage`, `customer_data`, `download` |
| `audit` | `read`, `entity.read`, `export`, `verify`, `siem.manage` |
| `retention` | `read`, `manage` |

#### Language and translation

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `translation` | `use`, `reply_preview`, `provider.manage`, `glossary.read`, `glossary.manage`, `usage.read` |

#### Admin

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `workspace` | `read`, `settings.edit`, `terminology.manage`, `branding.manage`, `domain.manage`, `regional.manage`, `delete`, `owner.transfer` |
| `blueprint` | `read`, `apply`, `manage`, `export`, `import` |
| `config` | `version.read`, `version.restore`, `export`, `import` |
| `team` | `read`, `create`, `edit`, `key.change`, `archive`, `reparent`, `private.view_all`, `member.manage`, `settings.read`, `settings.workflow.edit`, `settings.cycles.edit`, `settings.triage.edit`, `settings.estimates.edit`, `settings.servicedesk.edit`, `settings.defaults.edit`, `settings.git.edit`, `settings.collaboration.edit` |
| `member` | `read`, `invite`, `invite.guest`, `invite.customer`, `suspend`, `remove`, `role.assign`, `admin.manage`, `owner.manage` |
| `invitation` | `manage` |
| `group` | `read`, `manage` |
| `role` | `read`, `manage`, `override.manage`, `publish`, `import_export` |
| `realm` | `read`, `manage`, `test` |
| `scim` | `manage` |
| `security_policy` | `read`, `manage` |
| `access` | `request.create`, `request.read`, `request.review` |
| `elevation` | `grant`, `revoke`, `read` |
| `view_as` | `use` |
| `authz` | `explain.any` |
| `access_review` | `read`, `manage`, `export` |

#### Billing

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `billing` | `read`, `manage` |
| `plan` | `usage.read` |
| `instance` | `console.access`, `workspace.manage`, `settings.manage`, `plan.assign`, `license.manage`, `health.read`, `user.manage`, `audit.read` |

#### Search and AI

| Sub-row (resource) | Atoms (action part) |
|---|---|
| `search` | `use`, `semantic`, `attachments`, `reindex` |
| `ai` | `use`, `triage.suggest`, `reply.draft`, `duplicate.detect`, `provider.manage`, `usage.read` |
| `agent` | `assign` |
| `loop` | `read`, `manage`, `run`, `capability.grant`, `budget.manage` |

Behaviour of the editor rows:
- **Row cell** for a sub-row shows the aggregate of its atoms: all allow = Allow, mixed = "Partial" (click to expand), none = Inherit; condition badges (`own`, `customer`, `status`) appear when every allowed atom in the row carries it. Bulk toggle on a row group sets all editable atoms of that row, skipping ceiling-blocked, plan-locked and baseline atoms.
- **Greyed cells**: member-type ceiling (customer and guest columns for internal-only atoms), plan lock (shows the plan name), baseline atoms (hidden), instance atoms (hidden row group "Instance" shown only in the instance console).
- **Dynamic rows** appear as two special sub-rows: *Transitions* renders the team's workflow as a from x to grid (cell = allow, deny, open) with an "any from" and "any to" row/column for the partial wildcards; *Fields* renders the field list with columns View and Edit (cell = allow, deny, open) plus search. Both write the dynamic atoms of section 1.6 and show the "restricted to" list when a target is closed.
- **Scoped override panel** (decided Nov 16): scope types offered are workspace, team, project, issue type, status transition, field, customer organisation, label. Choosing *status transition* or *field* picks the target and writes the dynamic atom (storage scope stays workspace or the optional second scope); the other scope types write `role_permissions.scope_type/scope_id`. Only scopes listed for each atom in section 2 are selectable for that atom.
- **Condition picker** offers only the conditions listed for the atom (own_only, same_customer, status_category_in with a category multi-select).
- "Show only differences" compares two or more roles over the atoms; "reset to blueprint default" restores the seed in section 4 for the chosen row group.
- **Search** matches atom id, description and translated name.

---

## 6. Traceability: every UI page action to atoms

Every control in `ui/*.md` is listed with the atom or atoms that guard its API call. "Plan" columns are omitted because the plan key is part of each atom (section 2). Actions marked **none** are client-only or purely personal and need no atom. Where several atoms are listed, **all** must pass (for example a priority change needs `issue.update` and `field.priority.edit`). Any new UI action must add a row here in the same change.

### 6.1 shell.md
| Action or control | Atoms |
|---|---|
| Sidebar and `GET /v1/me/navigation` computed server-side | `me.permissions.read`, plus the item atoms below, plan entitlements |
| Workspace switcher, workspace name, branding in shell | `workspace.read` |
| New issue button, `C` | `issue.create` |
| Inbox item, bell, badge, quick panel | `me.notifications.manage` |
| My issues (`G M`) | `issue.read` |
| Favorites section, `Shift+F` | `me.favorites.manage` |
| Teams tree (team, Issues, Cycles, Projects, Views children) | `team.read`, `issue.read`, `cycle.read`, `project.read`, `view.read` |
| Workspace block: Projects, Views, Customers, Dashboards, Roadmap | `project.read`, `view.read`, `customer.read`, `dashboard.read`, `roadmap.read` |
| Settings entry (visible if any admin atom is held) | any atom of the `Admin`, `Automation`, `Integrations and API`, `Data`, `Billing` UI rows |
| Command menu `Mod+K` entries (filtered per entry atom) | `search.use`, `issue.create`, `issue.update`, `me.prefs.edit`, admin entries use their page atoms |
| Prefix search `i p u t l f d` | `search.use`, `member.read` (`u`), `team.read` (`t`), `label.read` (`l`), `view.read` (`f`), `doc.read` (`d`) |
| Command menu AI prompt (Phase 4) | `ai.use` |
| Customise sidebar (reorder, hide, pin, collapse) | `me.layout.edit` |
| Admin sets workspace default layout and locks | `workspace.settings.edit` |
| Fullscreen toggle `G F`, recents clock, theme, language | none (client only); language and theme persist via `me.prefs.edit` |
| Customer layout (My tickets, New ticket, Knowledge base, profile) | `issue.read`, `issue.create`, `kb.read`, `me.profile.edit` |
| 403 page, "request access" button | `access.request.create` (internal and guest-excluded, see D-perm-12) |
| Why-can't-I explainer on 403 | `me.permissions.read` (own), `authz.explain.any` (others) |
| Realtime `GET /v1/events` | `issue.read` and per-entity read atoms (events filtered by visibility) |
### 6.2 issue-list.md
| Action or control | Atoms |
|---|---|
| List, table, board render | `issue.read`, `field.<key>.view` per column |
| Tabs All, Active, Backlog, Cycles, Projects, Views | `issue.read`, `cycle.read`, `project.read`, `view.read` |
| Triage tab and keys `1` `2` `3` `H` | `issue.triage` (+ `issue.relation.manage` for duplicate) |
| Support queue tab | `servicedesk.read`, plan `service_desk` |
| SLA column | `sla.read` |
| Customer badge column | `customer.read`, `field.customer.view` |
| Assignee avatars | `field.assignees.view` |
| Column picker, density, group, sub-group, sort | `me.prefs.edit` |
| Team default grouping (admin) | `team.settings.defaults.edit` |
| Hide or reorder team tabs (system views) | `view.pin` |
| Inline status picker, `S`, drag between columns | `issue.transition`, `workflow.transition.<from>.<to>`, gates |
| Priority `P` | `issue.update`, `field.priority.edit` |
| Assignee `A` | `issue.update`, `field.assignees.edit` |
| Assign to me `I`, hover action, claim | `issue.assign.self` |
| Labels `L` | `issue.update`, `field.labels.edit`, `label.assign` |
| Project `Shift+P` | `issue.update`, `field.project.edit` |
| Cycle `Shift+C` | `issue.update`, `field.cycle.edit` |
| Estimate `Shift+E`, due date `Shift+D` | `issue.update`, `field.estimate.edit`, `field.due_date.edit` |
| Manual drag order | `issue.update` |
| Open peek, Quick look `Space`, `Enter` | `issue.read` |
| Context menu copy link, key, branch name | `issue.read` |
| Context menu move team | `issue.move_team` |
| Context menu create sub-issue | `issue.create` |
| Context menu delete, `Mod+Delete` | `issue.delete` |
| Archive | `issue.archive` |
| Bulk bar select, batch update (<=250) | `issue.bulk_update` + per-item atoms |
| Undo `Mod+Z` | `issue.restore` + atom of the undone action |
| Subscribe `Shift+S` | `issue.subscribe` |
| Filter builder, text query | `issue.read` |
| Save view `Alt+V` | `view.create` |
| Inline quick add, `C` in group | `issue.create` |
| Board WIP limits (Phase 2) | `workflow.edit` |
| Board swimlanes | `me.prefs.edit` |
| Export current list | `export.view` |
| Queue views Unassigned, Mine, Breaching soon | `servicedesk.read`, `servicedesk.queue.manage` (edit defaults) |
### 6.3 issue-detail.md
| Action or control | Atoms |
|---|---|
| Open peek or full page | `issue.read` |
| Change type from header icon | `issue.type.change` |
| Origin chip and Origin group | `field.origin.view` |
| Favorite `Shift+F` | `me.favorites.manage` |
| Subscribe `Shift+S`, manage subscribers `Shift+W` | `issue.subscribe`, `issue.subscriber.manage` |
| Share button (guest share, copy link) | `issue.share.guest` |
| Title inline edit | `issue.update`, `field.title.edit` |
| Description, Acceptance criteria, Resolution notes editors | `issue.update`, `field.description.edit`, `field.acceptance_criteria.edit`, `field.resolution_notes.edit` |
| Description history | `issue.description_history.read`, `issue.description_history.restore` |
| Inline comments on selection `Shift+Q` | `comment.inline.create` |
| Checklist, convert to sub-issue | `issue.checklist.manage`, `issue.create` |
| Sub-issues list and inline add | `issue.read`, `issue.create` |
| Relations add or remove | `issue.relation.manage` |
| Mark as duplicate (move to Duplicate status, link) | `issue.relation.manage`, `issue.transition` |
| Attachments grid, download | `attachment.read`, `attachment.read.internal` |
| Upload, paste, `Shift+A` | `attachment.upload` |
| Attachment visibility, delete | `attachment.visibility.set`, `attachment.delete` |
| Git links section | `issue.git_link.read` |
| Link or unlink, copy branch name | `issue.git_link.manage` |
| Create branch button | `git.branch.create` |
| Customer block (org, requester, requests) | `field.customer.view`, `field.requester.view`, `customer.read`, `customer_request.read` |
| Change customer or requester | `field.customer.edit`, `field.requester.edit` |
| Visible-to-customer toggle | `issue.visibility.customer.set` |
| SLA block | `sla.read` |
| SLA override | `sla.override` |
| Status picker `S`, reopen | `issue.transition`, `workflow.transition.<from>.<to>`, `issue.reopen` |
| Gate dialog, override | `gate.read`, `gate.override` |
| Priority, assignees, reporter, role fields | `field.priority.edit`, `field.assignees.edit`, `field.reporter.edit`, `field.<role_field_key>.edit` |
| Labels, components, issue type | `field.labels.edit`, `label.assign`, `field.components.edit`, `component.read` |
| Project, milestone, cycle, parent | `field.project.edit`, `field.milestone.edit`, `field.cycle.edit`, `field.parent.edit` |
| Estimate, original and remaining time, due and start date | `field.estimate.edit`, `field.original_estimate.edit`, `field.remaining_estimate.edit`, `field.due_date.edit`, `field.start_date.edit` |
| Affects and fix versions, environment | `version.read`, `field.affects_versions.edit`, `field.fix_versions.edit`, `field.environment.edit` |
| Custom fields | `field.<key>.view`, `field.<key>.edit` |
| Sidebar field layout for the viewer | `field.config.read` |
| History tab, filters | `issue.history.read` |
| Worklog tab, add time `W`, inline Log time | `worklog.read`, `worklog.create`, `worklog.edit`, `worklog.delete` |
| Worklog customer-visible flag | `worklog.visibility.set` |
| Customer view of worklogs | `worklog.read.customer` |
| Links tab | `issue.read`, `issue.git_link.read` |
| Comment composer, internal note | `comment.create.internal` |
| Comment composer, external reply | `comment.create.external` |
| Switch comment visibility after posting | `comment.visibility.change` |
| Read internal comments | `comment.read.internal` |
| Read external comments | `comment.read.external` |
| Reply (thread), edit, delete, "edited" | `comment.create.external`, `comment.create.internal`, `comment.edit`, `comment.delete` |
| Reactions | `comment.react` |
| Resolve thread | `comment.thread.resolve` |
| Canned responses picker | `canned.read` |
| Translate comment | `translation.use` |
| Mentions picker | `member.read` |
| Admin disables comment features | `comment.settings.manage` |
| Customer view reopen button | `issue.reopen` |
| Customer edit of limited fields | `field.<key>.edit` + field config `customer_editable` |
| Customer sees assignee names or team name | `field.assignees.view` + team setting `show_assignee_to_customers` |
| Field-config API | `field.config.read` |
| Offline queued writes (replayed) | same atoms as the online action, re-checked on replay |
### 6.4 issue-create.md
| Action or control | Atoms |
|---|---|
| Open modal, create, create more, inline create | `issue.create` |
| Team picker | `team.read` |
| Issue type picker | `issue_type.read` |
| Template picker `Alt+C` | `issue.template.read` |
| Properties chips (status, priority, assignee, labels, project, cycle, due, estimate) | `field.<key>.edit` per field, `label.assign` |
| Initial status choice | `issue.transition`, `workflow.transition.*.<to>` (create-time role restriction gate) |
| Customer block and requester picker | `customer.read`, `field.customer.edit`, `field.requester.edit` |
| Sub-issue rows | `issue.create` |
| Attachments at create | `attachment.upload` |
| Duplicate hints | `issue.read`, `search.use`; vectors need `ai.duplicate.detect` |
| Drafts and Resume draft | `me.drafts.manage` |
| Create URL `/new?...` | `issue.create` |
| Create config API | `field.config.read` |
| Customer New ticket page | `issue.create` (customer), `field.<key>.edit` + `customer_editable` |
| Role field defaults filled from project or team | `role_field.defaults.manage` (to edit them), none to consume |
### 6.5 admin-workflow.md
| Action or control | Atoms |
|---|---|
| Issue types list, create, edit, archive, hierarchy | `issue_type.read`, `issue_type.manage` |
| Enable types per team, map workflow | `issue_type.enable` |
| Workflows list and usage counts | `workflow.read` |
| Workflow editor (statuses, colours, SLA pause, default status) | `workflow.edit` |
| Transition matrix, per-transition roles, required comment | `workflow.transitions.edit` |
| Per-transition roles as permission atoms | `role.override.manage` (writes `workflow.transition.<from>.<to>` rows) |
| Gates (required fields, role, PR merged) | `gate.read`, `gate.manage` |
| Publish workflow, diff, validation | `workflow.publish`, `config.version.read` |
| Delete or archive status with replacement | `workflow.status.delete` |
| Status visibility per team, role, group | `workflow.status.visibility.manage` |
| Team workflow settings (default workflow, transition mode, duplicate behaviour) | `team.settings.workflow.edit` |
| Triage on or off | `team.settings.triage.edit` |
| Change an issue type with different workflow (mapping dialog) | `issue.type.change` |
| Allowed moves API | `workflow.read` |
### 6.6 admin-fields.md
| Action or control | Atoms |
|---|---|
| Field catalogue list | `field.definition.read` |
| Create, edit, archive custom field | `field.definition.manage` |
| Role fields definitions | `role_field.manage` |
| Configuration matrix edit (any layer) | `field.config.edit` |
| Edit permission column (roles or groups per field) | `field.config.edit` + writes `field.<key>.edit` rows via `role.override.manage` |
| Publish matrix | `field.config.publish` |
| Change type preview and convert | `field.convert` |
| Backfill when required | `field.backfill` |
| Usage report | `field.usage.read` |
| Preview pane for chosen role | `field.config.read` |
| Duplicate config to another scope | `field.config.edit` |
### 6.7 admin-teams.md
| Action or control | Atoms |
|---|---|
| Teams list, open team | `team.read` |
| Create team | `team.create` |
| General tab edit, private flag, icon, reorder | `team.edit` |
| Key change | `team.key.change` |
| Archive team | `team.archive` |
| Parent and sub-team inheritance toggles | `team.reparent` |
| See private teams without membership (admin) | `team.private.view_all` |
| Members tab add, remove, team role | `team.member.manage` |
| Team invitations | `invitation.manage` |
| Read effective settings and source badge | `team.settings.read` |
| Workflow tab | `team.settings.workflow.edit`, `issue_type.enable`, `workflow.status.visibility.manage` |
| Cycles tab | `team.settings.cycles.edit` |
| Triage tab | `team.settings.triage.edit` |
| Estimates tab | `team.settings.estimates.edit` |
| Service desk tab | `team.settings.servicedesk.edit` |
| Service desk: SLA policy, calendar | `sla.policy.manage`, `sla.calendar.manage` |
| Service desk: support email addresses | `email.address.manage` |
| Service desk: canned responses | `canned.manage` |
| Service desk: CSAT on or off | `csat.manage` |
| Service desk: customer visibility mode, hide label | `customer.visibility.manage` |
| Defaults tab (assignee, labels, templates, role-field defaults) | `team.settings.defaults.edit`, `issue.template.manage`, `component.manage`, `role_field.defaults.manage` |
| Git tab | `team.settings.git.edit`, `integration.git.manage` (connect), `issue.git_link.manage` |
| Collaboration and visibility tab | `team.settings.collaboration.edit`, `comment.settings.manage` |
| Components under team | `component.manage` |
### 6.8 admin-workspace.md
| Action or control | Atoms |
|---|---|
| General (name, slug, language) | `workspace.settings.edit` |
| Terminology | `workspace.terminology.manage` |
| Blueprints list and preview | `blueprint.read` |
| Apply blueprint, additive re-apply | `blueprint.apply` |
| Save as custom blueprint | `blueprint.manage` |
| Export or import blueprint, share | `blueprint.export`, `blueprint.import` |
| Branding, email templates | `workspace.branding.manage`, `email.template.manage` |
| Custom domain verify | `workspace.domain.manage` |
| Regional (languages, timezone, formats, business hours) | `workspace.regional.manage` |
| Workspace security page read and edit | `security_policy.read`, `security_policy.manage` |
| Upload limit | `attachment.limit.manage` |
| Webhook policy (allow internal opt-in) | `security_policy.manage` |
| Usage & limits | `plan.usage.read`, `billing.read` |
| Danger zone: export | `export.workspace` |
| Danger zone: delete workspace | `workspace.delete` |
| Danger zone: transfer owner | `workspace.owner.transfer` |
| Hide-from-customers label, Migrated label | `label.system.manage` |
### 6.9 admin.md
| Action or control | Atoms |
|---|---|
| Settings menu filtered by permission and plan | `me.permissions.read` + page atoms |
| Draft and publish (workflow, fields, roles, rules) | `workflow.publish`, `field.config.publish`, `role.publish`, `rule.publish`, `config.version.read` |
| Restore version | `config.version.restore` |
| Impact preview | the page's read atom |
| Notifications defaults page | `notification.defaults.manage`, `notification.lock.manage`, `notification.override.user` |
| Billing page | `billing.read`, `billing.manage` |
| Labels, Priorities names, Resolutions, Versions pages | `label.edit`, `workspace.terminology.manage`, `field.definition.manage`, `version.manage` |
| Components page | `component.manage` |
| Create label inline in picker or on Labels page | `label.create`, `label.edit` |
| Delete or merge labels | `label.delete` |
| Environment field options (Versions and environment page) | `environment.manage` |
| Config as code export or import | `config.export`, `config.import` |
| Instance console (operators only, `/instance/*`) | `instance.console.access`, `instance.workspace.manage`, `instance.settings.manage`, `instance.plan.assign`, `instance.license.manage`, `instance.health.read`, `instance.user.manage`, `instance.audit.read` |
### 6.10 admin-access.md
| Action or control | Atoms |
|---|---|
| Members list and filters | `member.read` |
| Invite member, bulk CSV, resend, revoke | `member.invite`, `invitation.manage` |
| Invite guest with expiry | `member.invite.guest` |
| Invite customer user (staff) | `member.invite.customer` |
| Change role, scoped assignments panel | `member.role.assign` |
| Suspend, remove | `member.suspend`, `member.remove` |
| Grant or revoke Admin or Owner | `member.admin.manage`, `member.owner.manage` |
| Transfer ownership | `workspace.owner.transfer` |
| Groups | `group.read`, `group.manage` |
| Roles matrix read, compare, show differences | `role.read` |
| Edit role draft, clone, reset to blueprint, delete | `role.manage` |
| Scoped override panel | `role.override.manage` |
| Publish role draft with impact | `role.publish` |
| Export or import role JSON | `role.import_export` |
| Role version history and restore | `config.version.read`, `config.version.restore` |
| Customers and customer admins page | `customer.read`, `customer.contact.manage`, `customer.edit` |
| Customer visibility filter editor | `customer.visibility.manage` |
| Domain auto-join | `customer.domain.manage` |
| Customer admin invites and removes own users | `customer.org.member.manage` |
| Auth realms list, edit | `realm.read`, `realm.manage` |
| Test login | `realm.test` |
| Enforce 2FA, SSO policy | `security_policy.manage` |
| SCIM | `scim.manage` |
| View as | `view_as.use` |
| Why-can't-I explainer (own) | `me.permissions.read` |
| Explainer for another user | `authz.explain.any` |
| Create access request | `access.request.create` |
| See and review access requests (Inbox item) | `access.request.read`, `access.request.review` |
| Temporary elevation grant, revoke, list | `elevation.grant`, `elevation.revoke`, `elevation.read` |
| Access review report, schedule, sign-off, CSV | `access_review.read`, `access_review.manage`, `access_review.export` |
| `GET /v1/permissions` | `role.read` |
| `GET /v1/me/permissions` | `me.permissions.read` |
### 6.11 admin-automation.md
| Action or control | Atoms |
|---|---|
| Rules list | `rule.read` |
| Create rule, import JSON | `rule.create`, `rule.template.use` |
| Edit rule draft, delay, actions | `rule.edit` |
| Delete rule | `rule.delete` |
| Publish rule, versions | `rule.publish` |
| Enable or disable, auto-disable re-enable | `rule.enable` |
| Test run dry | `rule.test` |
| Run once for real | `rule.test.live` |
| Rule templates | `rule.template.use` |
| Order, stop-processing flag, overlap checker | `rule.order.manage` |
| Run history, explainer | `rule.run.read` |
| Limits and usage | `rule.usage.read` |
| Raise limits above defaults | `rule.limit.raise` |
| Run as system | `rule.runas.system` |
| Run as owner, restricted role, allowed groups | `rule.runas.restricted` |
| Gates listed here | `gate.read`, `gate.manage` |
| Incoming webhooks per rule | `rule.webhook_in.manage` |
| Channel routing page | `channel_route.manage` |
| Rule actions execute as actor | the atom of each action, checked at publish and at run time |
### 6.12 admin-data.md
| Action or control | Atoms |
|---|---|
| Import wizard steps, dry run, run, pause | `import.create` |
| Private fast path, bypass gates | `import.bypass_gates` |
| Job history, logs, mapping presets | `import.read` |
| Rollback | `import.rollback` |
| Sync connectors list, health | `sync.connector.read` |
| Create, edit, pause, field ownership, conflict policy | `sync.connector.manage` |
| Manual review queue | `sync.conflict.resolve` |
| Unlink synced item | `sync.unlink` |
| Export view CSV, JSON, XLSX | `export.view` |
| Full workspace export | `export.workspace` |
| Linear or Jira compatible export | `export.compat` |
| Scheduled exports | `export.scheduled.manage` |
| Download export file | `export.download` |
| Include customer data unredacted | `export.customer_data` |
| Audit log list and search | `audit.read` |
| Audit trail from an entity | `audit.entity.read` |
| Audit CSV | `audit.export` |
| Verify hash chain | `audit.verify` |
| SIEM stream | `audit.siem.manage` |
| Retention read and edit | `retention.read`, `retention.manage` |
| Purge a deleted issue before the retention delay | `issue.purge` |
| Translation providers, budget, privacy | `translation.provider.manage` |
| Glossary list, applied-terms test | `translation.glossary.read` |
| Glossary edit, CSV | `translation.glossary.manage` |
| Translation usage | `translation.usage.read` |
### 6.13 admin-integrations.md
| Action or control | Atoms |
|---|---|
| Overview cards | `integration.read` |
| Connect Git provider, repos, webhooks | `integration.git.manage` |
| Connect Slack, Teams | `integration.slack.manage`, `integration.teams.manage` |
| Email provider, inbound config | `integration.email.manage` |
| Support addresses | `email.address.manage` |
| Custom sender domain | `email.domain.verify` |
| Email templates | `email.template.manage` |
| Suppression list | `email.suppression.manage` |
| Rotate, disconnect | `integration.credentials.rotate` |
| Link my own Slack or Git account | `integration.account.link` |
| Channel routing rules | `channel_route.manage` |
| Webhooks list, deliveries | `webhook.read` |
| Create, edit, disable, test webhook | `webhook.manage` |
| Reveal or rotate secret | `webhook.secret.rotate` |
| Redeliver | `webhook.redeliver` |
| Include internal data opt-in | `webhook.internal.enable` |
| Personal API keys | `apikey.personal.manage` |
| Workspace API keys, app users | `apikey.workspace.manage` |
| List or revoke any key | `apikey.read.all`, `apikey.revoke.any` |
| Applications list and edit | `oauth_app.read`, `oauth_app.manage` |
| Approve third-party app | `oauth_app.approve` |
| Revoke any grant | `oauth_grant.revoke` |
| Authorize app for myself | `oauth.authorize` |
| MCP use | `mcp.use` |
| MCP enable, allow-list, tokens | `mcp.manage` |
| Rate-limit usage panel | `api.usage.read` |
| API explorer | `api.explorer.use` |
### 6.14 admin-sla.md
| Action or control | Atoms |
|---|---|
| Policies list, create, edit, applicability, per-type override | `sla.read`, `sla.policy.manage` |
| Calendars, holidays | `sla.calendar.manage` |
| Pause rules (statuses) | `sla.policy.manage`, `workflow.edit` (status flag) |
| Escalations | `sla.escalation.manage` |
| Reports and export | `sla.report.read`, `export.view` |
| Ticket SLA override | `sla.override` |
| Recalculate open tickets | `sla.recalculate` |
### 6.15 customers-support.md
| Action or control | Atoms |
|---|---|
| Customers list, detail, tabs | `customer.read` |
| Create customer | `customer.create` |
| Edit customer, tier, owner | `customer.edit` |
| Contacts tab, invite contact | `customer.contact.manage`, `member.invite.customer` |
| Notes | `customer.note.manage` |
| Requests tab, capture, edit, delete, link | `customer_request.read`, `customer_request.create`, `customer_request.edit`, `customer_request.delete`, `customer_request.link` |
| Tickets tab | `issue.read` |
| Revenue and ARR | `customer.financial.read`, `customer.financial.edit` |
| Tiers and contracts | `customer.tier.manage` |
| SLA and contract tab | `sla.read`, `sla.calendar.manage` |
| Settings tab (visibility, hide label, assignee display) | `customer.visibility.manage` |
| Health score weights | `customer.health.manage` |
| Merge customers | `customer.merge` |
| Archive or delete customer | `customer.delete` |
| CSV import, CRM connector | `customer.import` |
| Customer admin views own org | `customer.org.read` |
| Support queue views | `servicedesk.read` |
| Claim, claim next | `servicedesk.queue.claim`, `issue.assign.self` |
| Presence and collision warning | `servicedesk.presence` |
| Agent composer external reply or internal note | `comment.create.external`, `comment.create.internal` |
| Send and set status | `issue.transition`, `workflow.transition.<from>.<to>` |
| Canned responses insert | `canned.read` |
| Macros run | `macro.read`, `macro.run` |
| Macros create or edit | `macro.manage` |
| Translate-my-reply preview | `translation.reply_preview` |
| Merge tickets | `issue.merge` |
| CSAT results | `csat.read` |
| CSAT enable and templates | `csat.manage` |
| Customer answers CSAT | `csat.respond` |
| Customer context panel | `customer.read`, `customer_request.read` |
| Queue defaults and round robin | `servicedesk.queue.manage` |
### 6.16 dashboards.md
| Action or control | Atoms |
|---|---|
| Dashboards list, open, TV mode, favorites | `dashboard.read` |
| Create dashboard | `dashboard.create` |
| Edit layout and widgets | `dashboard.edit` |
| Delete dashboard | `dashboard.delete` |
| Share to user, group, role, team | `dashboard.share` |
| Share link, TV token | `dashboard.share_link.manage` |
| Scheduled email or Slack, PNG or PDF | `dashboard.schedule.manage` |
| Widget data (analytics query) | `analytics.query` |
| Drill-down to issue list | `issue.read` |
| CSV per widget | `export.view` |
| Global filters | `analytics.query` |
| Role template dashboards from blueprint | `blueprint.apply` |
| BI read-only access | `bi.access.manage` |
### 6.17 inbox.md
| Action or control | Atoms |
|---|---|
| Inbox list, read, unread, snooze, archive, delete | `me.notifications.manage` |
| Preview pane | `issue.read` |
| Unsubscribe `Shift+S` | `issue.subscribe` |
| Own preference matrix | `me.notifications.manage` |
| Admin default or override per user | `notification.defaults.manage`, `notification.override.user` |
| Lock mandatory types | `notification.lock.manage` |
| Triage keys in Triage inbox | `issue.triage` |
| Access request item | `access.request.review` |
| Customer notification centre | `me.notifications.manage` |
### 6.18 knowledge-docs.md
| Action or control | Atoms |
|---|---|
| Browse and search KB (customer layout, public) | `kb.read`, `search.use` |
| Public site (no login) | none (anonymous public origin, only published public articles; configured by `kb.public_site.manage`) |
| Deflection suggestions while typing a ticket | `kb.read` |
| Internal articles in agent composer | `kb.read.internal` |
| Insert article in reply | `kb.read.internal`, `comment.create.external` |
| Author, edit draft, translations | `kb.author`, `translation.use` |
| Review step | `kb.review` |
| Publish, schedule | `kb.publish` |
| Delete article | `kb.delete` |
| Categories and audiences | `kb.category.manage` |
| Helpful feedback | `kb.feedback.create` |
| Feedback, no-result log | `kb.feedback.read` |
| Public site settings | `kb.public_site.manage` |
| Documents list, open | `doc.read` |
| Create document or folder | `doc.create` |
| Edit, collaborate, drag in tree | `doc.edit` |
| Delete document | `doc.delete` |
| Comments, inline comments on docs | `doc.comment` |
| Version history restore | `doc.history.restore` |
| Doc templates | `doc.template.manage` |
| Embeds of views and dashboards | `view.read`, `dashboard.read` |
### 6.19 planning.md
| Action or control | Atoms |
|---|---|
| Projects list, detail, tabs | `project.read` |
| Create project `C` | `project.create` |
| Edit project, status, health, priority, lead | `project.edit` |
| Delete or archive project | `project.delete`, `project.archive` |
| Project members and role defaults | `project.member.manage`, `role_field.defaults.manage` |
| Post update | `project.update.post` |
| Dependencies | `project.dependency.manage` |
| Resources | `project.resource.manage` |
| Project templates | `project.template.manage` |
| Milestones | `milestone.manage` |
| Add selected issues to project `Shift+P` | `field.project.edit` |
| Cycles list, current, charts | `cycle.read` |
| Create, edit cycles | `cycle.manage` |
| Planning view assign to cycle `Shift+C` | `field.cycle.edit`, `cycle.read` |
| Capacity edit | `cycle.capacity.edit` |
| Complete cycle, rollover, undo | `cycle.complete` |
| Review notes | `cycle.review.edit` |
| Roadmap view and filters | `roadmap.read` |
| Roadmap drag dates | `project.edit` |
| Roadmap export | `roadmap.export` |
| Roadmap share link | `roadmap.share.manage` |
| Releases list | `release.read`, `version.read` |
| Create or edit release | `release.manage`, `version.manage` |
| Publish release notes, post to chat or customers | `release.notes.publish` |
| Move unresolved issues to next release | `field.fix_versions.edit` |
### 6.20 preferences.md
| Action or control | Atoms |
|---|---|
| Appearance, regional, behaviour, accessibility, layout, shortcuts | `me.prefs.edit` |
| Notifications matrix | `me.notifications.manage` |
| Profile, avatar | `me.profile.edit` |
| Personal API keys | `apikey.personal.manage` |
| Connected accounts | `integration.account.link` |
| Sessions and devices | `me.sessions.manage` |
| Translation preferences | `me.prefs.edit`, `translation.use` |
| Reset sidebar layout, manage favorites | `me.layout.edit`, `me.favorites.manage` |
### 6.21 responsive-pwa.md
| Action or control | Atoms |
|---|---|
| Phone and tablet layouts | same atoms as desktop |
| Camera attach | `attachment.upload` |
| Voice to text | none (client only) |
| Web push registration and revoke | `me.notifications.manage` |
| Offline cache read | `issue.read` (cache purged on permission loss) |
| Queued writes replay | atom of the underlying action |
| `GET /v1/sync?since=` | `issue.read` and per-entity read atoms |
### 6.22 views-search-home.md
| Action or control | Atoms |
|---|---|
| Views list tabs, open | `view.read` |
| Create view, query editor | `view.create` |
| Share with people, groups, roles, teams, workspace | `view.share` |
| Customer-visible view | `view.share.customer` |
| Edit, delete, versions restore | `view.edit`, `view.delete`, `view.version.restore` |
| Subscribe | `view.subscribe` |
| Pin as tab or sidebar | `view.pin` |
| Share link | `view.share_link.manage` |
| Public snapshot | `view.public_snapshot` |
| Quick search `/`, results page | `search.use` |
| Semantic or natural-language search | `search.semantic` |
| Attachment text search | `search.attachments` |
| Search internal comments | `comment.read.internal` (applied as predicate) |
| Reindex | `search.reindex` |
| My issues, Assigned, Created, Subscribed, Activity, Mentioned, Reported | `issue.read` |
| Home widgets | `issue.read`, `dashboard.read`, `me.layout.edit` |
| Default home | `me.prefs.edit` |
| Triage accept dialog (team, type, priority, assignee, project, labels, component, SLA policy) | `issue.triage`, `field.priority.edit`, `field.assignees.edit`, `field.project.edit`, `field.labels.edit`, `field.components.edit`, `field.sla_policy.edit`, `issue.move_team`, `issue.type.change` |
| Decline with reason and notify requester | `issue.triage`, `comment.create.external` |
| Duplicate from triage | `issue.triage`, `issue.relation.manage` |
| Auto triage suggestions | `ai.triage.suggest` |
### 6.23 Cross-cutting API behaviours
| Behaviour | Atoms |
|---|---|
| Webhook payload excludes internal comments and hidden fields | `comment.read.internal` and `field.<key>.view` evaluated for the webhook identity; opt-in `webhook.internal.enable` |
| Importer private path | `import.bypass_gates` |
| Sync and imports create content as origin actor | write atoms of the object created, checked for the connector identity |
| Rules acting as run_as actor | atom of each action |
| MCP tools | atoms of the underlying API call, plus `mcp.use` |
| OAuth app as app user | atoms held by the app user role, never more than the authorising user |
| API keys | subset of the creator atoms intersected with key scope `read`, `write`, `admin` |
| Gate failure 422 and atomic retry | `gate.read`, `gate.override` |
| Customer visibility predicate on every list | `issue.read` with `same_customer`, visibility mode, filter, hide label |
| Share tokens (view, dashboard, roadmap) | token holder gets no atoms; token scope compiled to a read-only predicate |
### 6.24 Later-phase surfaces (feature catalog K, C11-C14, N1; discovery R7.4)
| Action or control | Atoms |
|---|---|
| Agent reply drafts in the support composer | `ai.reply.draft` |
| Triage suggestion chips | `ai.triage.suggest` |
| AI provider, token budgets | `ai.provider.manage` |
| AI usage dashboard | `ai.usage.read` |
| Assign or delegate to an agent app user | `agent.assign` |
| Loops list, run history | `loop.read` |
| Create, edit, publish loops and templates | `loop.manage` |
| Run now, pause loop | `loop.run` |
| Loop capabilities (team scope, code access, web access) | `loop.capability.grant` |
| Per-loop AI budget | `loop.budget.manage` |


### 6.25 Coverage statement
Every atom in section 2 appears in at least one row of section 6, and every atom named in section 6 exists in section 2 (dynamic families matched by pattern). This was verified in both directions when the file was generated. When editing by hand, keep both directions true; the permission codegen should add the same check as a CI test.

---

## 7. DECISIONS-NEEDED

Format: question, options, **recommended default** (already used in the catalogue), impact if wrong. None of these blocks other work.

### D-perm-1: Deny precedence across scopes
- Question: does an explicit deny always win, or does the most specific scope win (so a team-level allow can override a workspace-level deny)?
- Options: (a) deny always wins (ADR-008 as written); (b) most specific scope wins, deny wins on ties; (c) per-role flag.
- **Recommended default: (a).**
- Impact if wrong: admins who deny broadly and want exceptions must restructure roles; moving to (b) later is a breaking semantic change for existing deny rows.

### D-perm-2: How "restrict to roles" is represented for transitions and fields
- Question: how do we express "only Support lead may move X to Y" given default-open?
- Options: (a) implicit closure: any allow row on a specific transition/field closes it to others (section 1.6); (b) explicit `closed` flag on the transition/field, allow rows only add members; (c) expand into deny rows for every other role.
- **Recommended default: (a)**, with the role editor showing the "open" or "restricted to ..." state and a warning when a new allow row closes a target.
- Impact if wrong: (a) can surprise admins (adding one allow silently locks others). (c) breaks when new roles are added. Switching to (b) later is a data migration of one boolean.

### D-perm-3: Seeded rows for dynamic atoms
- Question: seed `workflow.transition.*.*`, `field.*.view` and `field.*.edit` as explicit allow rows on internal roles, or rely on open-by-default?
- Options: (a) open-by-default, no seeded rows for internal roles; customer and guest roles get seeded `field.*.view` and limited `field.*.edit`; (b) seed explicit allows for everyone.
- **Recommended default: (a).** Keeps the matrix honest ("open" is visible) and new roles and new fields work without migration.
- Impact if wrong: audit exports show no explicit allow for common actions; compliance reviewers may prefer (b).

### D-perm-4: Scope for guest issue shares
- Question: `issue.share.guest` shares one issue. Do we add `issue` as a ninth scope type?
- Options: (a) shares are an internal implicit scope (`share`), not selectable in role overrides; (b) full `issue` scope available everywhere; (c) shares only through label/project scope.
- **Recommended default: (a).** The share row acts as a time-boxed assignment of the Guest role to one issue; it is invisible in the matrix and listed in the access review.
- Impact if wrong: (b) multiplies per-issue grants and slows predicate compilation.

### D-perm-5: Guest access levels
- Question: does Guest need read-only and comment variants as separate roles?
- Options: (a) one Guest role with a per-assignment `access_level` clamp (`read`, `comment`); (b) two roles Guest viewer and Guest commenter; (c) per-atom editing only.
- **Recommended default: (a).** The seed Guest role holds read and comment atoms; the clamp removes write atoms for `read`.
- Impact if wrong: role list grows; migration to (b) is a role split.

### D-perm-6: Who may use `export.view` by default
- Question: default breadth of list/view export.
- Options: (a) Owner, Admin, Developer lead, Product manager, Support lead, Viewer; (b) every internal role; (c) Owner and Admin only.
- **Recommended default: (a)** (ops and management need it; developers, QA and agents can be granted; data-exfiltration is limited to the people who run reports).
- Impact if wrong: friction for developers (grant later) or leakage risk (revoke later).

### D-perm-7: Access tools by plan
- Question: which plan includes View as, access requests, elevation and access reviews?
- Options: (a) tools Plus (`access_tools`), reviews Enterprise (`access_reviews`); (b) all Enterprise; (c) all plans.
- **Recommended default: (a).** Not in `16-editions-and-plans.md`; proposal only.
- Impact if wrong: pricing and support load; entitlements are a single key change.

### D-perm-8: Do customers see labels, components, SLA, assignees?
- Question: default customer visibility of classification atoms.
- Options: (a) customers hold no `label.read`, `component.read`, `sla.read`; assignee shown per team setting; versions only via config; (b) allow read with per-item customer_visible flags.
- **Recommended default: (a).** Fewer exposure paths (the hide-from-customers label is itself a label).
- Impact if wrong: portals feel sparse; adding `label.read` with a `customer_visible` label flag is additive.

### D-perm-9: Export entitlement on Free and Pro
- Question: `16-editions-and-plans.md` puts "audit log, retention, export" at Plus and above, but the catalogue includes CSV export (I3, P1) and cutover use.
- Options: (a) follow the table: `export` Plus, `export_full` Enterprise; (b) basic view export on every plan, full export Plus.
- **Recommended default: (a)** to match the file, but flagged because migrating out of Draqen is a trust point.
- Impact if wrong: Free users cannot leave; trivial to change by moving the key to `core`.

### D-perm-10: Who can create and edit rules
- Question: rule authoring breadth.
- Options: (a) Owner, Admin, Developer lead, Product manager, Support lead may create; edit and delete only own rules unless Owner/Admin; (b) Owner and Admin only; (c) all internal members.
- **Recommended default: (a)** with `rule.runas.system` and `rule.limit.raise` restricted (`rule.runas.restricted` for leads), and publish-time check that run_as can perform the actions (C19).
- Impact if wrong: (b) bottlenecks support leads; (c) risks cost and loops.

### D-perm-11: Self-service elevation
- Question: can a user elevate themselves?
- Options: (a) no; users file an access request and an admin grants `elevation.grant` (decided 24 h max); (b) pre-approved elevation roles per policy that users can claim with a reason.
- **Recommended default: (a).** Option (b) would add an atom `elevation.claim` later without breaking anything.
- Impact if wrong: admin load.

### D-perm-12: Access requests for guests and customers
- Question: admin-access.md decided customers cannot file access requests. Guests?
- Options: (a) guests cannot either; (b) guests can request more access to the item they were shared.
- **Recommended default: (a);** `access.request.create` is internal-only. The 403 page for guests and customers shows the admin contact only.
- Impact if wrong: guests email admins instead.

### D-perm-13: Developer and Developer lead defaults
- Question: how much can a Developer destroy? (`issue.delete`, `comment.delete`, `attachment.delete` own-only vs any.)
- Options: (a) own-only for Developer, QA, PM, Support agent; any for Developer lead and Support lead; (b) any for all internal; (c) none for non-admins.
- **Recommended default: (a)** (matches the "Dev lead = Developer + more" description).
- Impact if wrong: recoverable (soft delete, restore, audit log).

### D-perm-14: Baseline atoms and Viewer
- Question: are baseline `me.*` atoms always on, and may Viewer hold personal write atoms (own views, API keys, favorites)?
- Options: (a) baseline always on, Viewer allowed personal views, favorites, read-scoped personal API keys; (b) Viewer fully read-only without personal keys.
- **Recommended default: (a);** `view.create` and `apikey.personal.manage` only affect the viewer's own objects, and key scope is clamped to `read` for Viewer.
- Impact if wrong: strict-compliance customers will disable these atoms on Viewer via a custom role.

### D-perm-15: Issue-level access control and security levels (Jira A4)
- Question: do we need per-issue security levels beyond label and customer scopes?
- Options: (a) no; use `label` scope with a deny on `issue.read` plus the hide-from-customers label; (b) add a dedicated "security level" field and atom family later.
- **Recommended default: (a).** The scope-by-label deny already covers confidential issues for internal roles.
- Impact if wrong: Jira-style migrations of security schemes need mapping work; (b) is additive.

### D-perm-16: Instance atoms outside role matrix
- Question: instance operators are a separate list, not a role.
- Options: (a) `instance_admins` list in instance config; (b) a special workspace `instance` role.
- **Recommended default: (a);** keeps tenants unable to grant or even see operator rights.
- Impact if wrong: onboarding of operators in multi-company mode may need a role-like UI.

