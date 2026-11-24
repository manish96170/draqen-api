# Addendum 06: permission atoms and plan entitlement keys added by `data-model/06-automation-integrations-platform.md`

Additions to `catalogs/permissions.md` (reconciliation R12). **One new atom in v0.3, plus three in v0.4 (interview patch P06/PCAT, section F).** Every other atom named in domain 06 already exists in the catalogue (drafted names that did not were mapped: `data-model/06-...md` section 27.2). The earlier draft atom `member.placeholder.merge` is replaced by `member.merge` from `catalogs/addenda/01-permissions.md`. Role codes: OW AD DV DL QA PM SA SL VW CA CU GU. Entitlement keys in section D complete catalogue 1.7.

## A. Catalogue rows (extend section 2.13)

### Integrations, webhooks, API keys, OAuth, MCP, email (`integrations`)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `integration.chat.use` | Use connected Slack or Teams from Draqen: link a chat thread to an issue, run slash commands, "create issue from message", post a route preview; acts only with the actor's own linked chat account (`integration.account.link`); never grants access to channels the connection cannot see | workspace,team | - | internal | `chat_integrations` | log | POST /v1/integrations/{slack,teams}/commands, POST /v1/issues/{id}/chat-thread, `chat_thread_links` |

## B. Default grants for the 12 built-in roles (matrix section 3.15 format)
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `integration.chat.use` | A | A | A | A | A | A | A | A | · | · | · | · |

Rationale: every working internal role may use chat shortcuts (same population as `issue.git_link.manage`); Viewer is read-only; customer and guest roles never act through staff chat integrations (the ceiling `internal` already forbids it).

## C. Machine-readable seed (catalogue section 4 YAML shape)
```yaml
  - {id: "integration.chat.use", scopes: "WT", conds: "-", mt: I, plan: chat_integrations, audit: log, grants: "OW AD DV DL QA PM SA SL"}
```
Dependency entry: `"integration.chat.use": ["integration.account.link"]` (warning only when the user has no linked chat account).

## D. Plan entitlement keys missing from catalogue 1.7 (new `feature_registry` rows)
Canonical names used by `data-model/06-...md` sections 24.1 and 25 (the matrix gives the per-plan values). Limits are `<area>.<limit>` and live in `plan_entitlements` rows, as 1.7 states.
| Key | Min plan | Source or note |
|---|---|---|
| `dashboards_adv` | Plus | Advanced dashboard widgets (`flow`, `sla`, `customer`, `time`); 04 spelling `dashboards.widget.*`; 16 row "Dashboards and insights: advanced" |
| `ai_byo_key` | Plus (proposed) | Bring-your-own AI provider key (16 "large / BYO key"); Bedrock provider needs only `ai` |
| `email_branding` | Plus (proposed) | Email template branding and custom footer/legal (03) |
| `cross_company` | Enterprise | Cross-company workspace mode, organizations, bridge (16 last-but-one row; 01) |
| `ip_allowlist` | Enterprise (proposed) | IP allow-list in the security policy (16 groups it with SSO and SCIM) |
Limit and quota keys (not in 1.7 by design): `members.max`, `custom_fields.max`, `workflows.max`, `statuses.per_workflow.max`, `groups.max`, `api_keys.max_per_user`, `oauth_apps.max`, `integrations.max_count`, `webhooks.max_count`, `api.rate_multiplier`, `storage.bytes`, `export.max_bytes`, `rules.runs_per_month`, `rules.actions_per_rule`, `rules.per_workspace`, `rules.max_delay_days`, `rules.limits_raisable`, `sla.policies.max`, `sla.calendars.max`, `email.addresses.max`, `email.custom_domains.max`, `customers.max`, `translation.chars_per_month`, `ai.tokens_per_month`, `audit.retention_days`.

## E. Mapping notes (no new atoms)
| 06 concept | Atom used | Note |
|---|---|---|
| Cross-workspace operator audit | `instance.audit.read` | draft name `audit.read.instance` |
| Rate-limit overrides, workspace plan and entitlement overrides | `instance.plan.assign` | no workspace-level override atom; raising rule limits is `rule.limit.raise` |
| Feature flags and instance config | `instance.settings.manage` | draft names `instance.flags.manage`, `instance.config.*` |
| Allowed export recipients | `export.scheduled.manage` | no separate recipients atom |
| Import mapping presets | `import.create` | |
| Merging an emailless import placeholder | `member.merge` (01 addendum) | |
| Queue and job inspection (instance) | `instance.health.read` | draft name `ops.jobs.read` |

## F. Interview patch P06/PCAT (v0.4, Nov 17): 3 new atoms, new entitlement keys
Checked against `catalogs/permissions.md` and addenda 01 to 06 on Nov 17: none of the three atoms existed. `security.level.read|manage|assign|override`, `security.default.manage`, `security.audit.read` belong to 02; `instance.workspace.manage` and the other `instance.*` atoms already exist (2.18, owned by 01).

### F.1 Catalogue rows
Retention (extends 2.15 next to `retention.read`/`retention.manage`):
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `retention.cleanup` | Mark items `not_important` or `keep` in bulk and run "delete not important" (preview of bytes freed, then purge of `not_important` only; `keep` exempt) for notifications, files and email messages | workspace | - | internal | `retention` | security | POST /v1/retention/importance, POST /v1/retention/cleanup (estimate, execute); Admin > Data > Retention |
Rules and automation (extends 2.12):
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `rule.manage.team` | Create, edit, publish, enable, disable and delete rules **of the actor's own team** (and its projects); effective only while the team setting `rules.leads_can_manage` is true (default false, 03); never grants `rule.runas.system`, `rule.limit.raise` or workspace-scope rules | team | - | internal | `rules` | log | POST/PATCH/DELETE /v1/rules with `scope=team` or `scope=project` of the actor's team; Admin > Automation team toggle |
Instance (extends 2.18):
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `instance.voucher.manage` | Create, edit, deactivate and list vouchers and manual workspace discounts (hosted deployments only); instance scope, not role-grantable | instance | - | internal | `instance_admin` | security | /v1/instance/vouchers, /v1/instance/workspaces/{id}/discounts |

### F.2 Default grants for the 12 built-in roles
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `retention.cleanup` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.manage.team` | · | · | · | A* | · | · | · | A* | · | · | · | · |
| `instance.voucher.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
`A*` = granted but effective only while `rules.leads_can_manage` is true for the team (D-perm-10 answer). Owner and Admin keep the plain `rule.*` atoms at workspace, team and project scope, so they need no `rule.manage.team` cell.

### F.3 Machine-readable seed
```yaml
  - {id: "retention.cleanup", scopes: "W", conds: "-", mt: I, plan: retention, audit: security, grants: "OW AD"}
  - {id: "rule.manage.team", scopes: "T", conds: "setting:rules.leads_can_manage", mt: I, plan: rules, audit: log, grants: "DL SL"}
  - {id: "instance.voucher.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
```
Dependencies: `"retention.cleanup": ["retention.read"]`, `"rule.manage.team": ["rule.read"]`.

### F.4 New plan entitlement keys (Linear-aligned, rows of `feature_registry`; values per plan in `data-model/06-...md` section 25)
| Key | Kind | Min plan | Note |
|---|---|---|---|
| `admin_roles` | boolean | Free | Built-in admin roles (Linear: included on all plans) |
| `private_teams`, `team_owners` | boolean | Plus | Linear |
| `sub_teams.max_depth` | limit | Plus 1, Enterprise 5 | Linear |
| `security_levels` | boolean | Plus (proposed) | S1 issue security levels; atoms `security.level.*` use this plan key |
| `releases`, `releases.max_pipelines` | boolean, limit | Plus (15 pipelines), Enterprise unlimited | Linear |
| `insights` | boolean | Plus | Linear |
| `web_forms` | boolean | Enterprise | Linear |
| `slack_intake`, `support_integrations` | boolean | Plus | Linear |
| `slack.workspaces.max`, `slack.private_channels`, `chat_channel_config`, `chat.teams_tenants.max` | limit, boolean | Enterprise (multiple) | Linear |
| `triage`, `triage_rules` | boolean | Free, Plus | Linear |
| `third_party_apps` | boolean | Pro | Linear: app management |
| `domain_claiming`, `hipaa`, `custom_terms`, `uptime_sla` | boolean | Enterprise | Linear |
| `support.level` | enum | Free `community`, Pro `email`, Plus `priority`, Enterprise `sla` | 16 row 24 |
| `teams.max`, `issues.max`, `upload.max_bytes` | limit | Free 2 / 250 / 10 MB | Linear |
| `seat_policy` | enum | all plans `all_active_humans` | 16 "Seats and discounts"; alternatives `internal_only`, `weighted` |
Value change of an existing key: `auth_realms` enum now `google` (Free, Pro), `oidc` (Plus), `all` (Enterprise); `config_as_code` moves to Enterprise; `guest_access`, `customers`, `service_desk`, `sla`, `email_channel`, `canned`, `kb` move to Plus (matrix notes in 06 section 25).

## E. F-doc requests (Nov 17): entitlement keys and aliases
No new permission atom (`mcp.manage`, `api.usage.read`, `retention.cleanup`, `audit.siem.manage` already exist). New `feature_registry` row and aliases from `data-model/06-...md` sections 24.1 and "F-doc requests resolved":
| Key | Min plan | Source or note |
|---|---|---|
| `members_all_admin` | Free only (T on Free, F on Pro, Plus, Enterprise, Internal) | F25 RULE-30: Linear Free behaviour, every internal member acts as Admin; authz hook, not a role grant |
Aliases accepted by `entitlements.Has()`: `issues_max` -> `issues.max` (F04); `storage_gb` -> `storage.bytes` (F05). `feature_registry.lock_mode` (F25) is a column, not a key. Plan placements proposed by F13 (`kb` Pro), F14 (`customers` Pro), F15 (`sla` Pro basic, Pro limits), F16 (`canned`, `email_channel` Pro) are **not** adopted: the matrix keeps them at Plus (06 section 25 note 8).
