# Addendum 05 (service desk): permission atoms missing from `catalogs/permissions.md`

Source: `data-model/05-service-desk.md` (reconciliation R12). Row format = catalogue section 2 (Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards). Grants use the catalogue's 12 role codes: OW owner, AD admin, DV developer, DL developer lead, QA qa, PM product manager, SA support agent, SL support lead, VW viewer, CA customer admin, CU customer user, GU guest. All other atoms used by file 05 already exist in section 2.10 (customers, requests, queue, SLA, macros, canned, CSAT), 2.13 (`email.address.manage`, `email.domain.verify`, `email.suppression.manage`, `integration.email.manage`) and 2.1/2.2/2.16 (`issue.*`, `comment.*`, `team.settings.servicedesk.edit`).

Totals: **6 new atoms** (v0.4 adds `email.message.mark`), 0 new entitlement keys (plans use `service_desk` and `email_channel`, both in catalogue 1.7).

## 1. Atom rows

### 1.1 Issues and intake (`servicedesk`, extends 2.10 and 2.1)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `issue.create.on_behalf` | Create a ticket for another requester or customer (set `reporter_id` / `customer_id` different from the caller; API intake source with `allow_customer_assertion`; agent "create on behalf") | workspace,team,customer | - | internal | `service_desk` | log | POST /v1/issues with `reporter` / `customer`; intake `api` source |
| `intake.manage` | Create, edit, disable intake sources (email, form, Slack, API): team, type, template, default priority, assignee, visibility | workspace,team | - | internal | `service_desk` | log | /v1/intake-sources; Admin > Teams > Service desk |

### 1.2 Email channel (`integrations`, extends 2.13)

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `email.message.read` | See email metadata and the thread panel of a ticket (headers, delivery and bounce state, match method); never to customers | workspace,team | - | internal | `email_channel` | none | GET /v1/issues/{id}/email-messages; "Email" panel |
| `email.raw.read` | Download the original `.eml` (raw message, all headers, personal data) | workspace,team | - | internal | `email_channel` | security | GET /v1/email-messages/{id}/raw |
| `email.quarantine.manage` | Review, release (create ticket or comment) or reject quarantined inbound mail | workspace,team | - | internal | `email_channel` | log | /v1/email/quarantine; POST .../release |
| `email.message.mark` | Mark an email message `normal`, `not_important` or `keep` (retention importance, P05.2); the purge of `not_important` items needs `retention.cleanup` (06) | workspace,team | - | internal | `email_channel` | log | PATCH /v1/email-messages/{id} `importance`; bulk mark in quarantine/failed lists |

## 2. Default grant matrix (catalogue 3.x format)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `issue.create.on_behalf` | A | A | · | · | · | · | A | A | · | · | · | · |
| `intake.manage` | A | A | · | · | · | · | · | A | · | · | · | · |
| `email.message.read` | A | A | · | · | · | · | A | A | · | · | · | · |
| `email.raw.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `email.quarantine.manage` | A | A | · | · | · | · | A | A | · | · | · | · |
| `email.message.mark` | A | A | · | · | · | · | A | A | · | · | · | · |

Customer and guest columns are `·` by member-type ceiling (all six atoms are internal-only).

## 3. Machine-readable seed (catalogue section 4 grammar)

```yaml
group: servicedesk_addendum_05
atoms:
  - {id: "issue.create.on_behalf", scopes: "WTC", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SA SL"}
  - {id: "intake.manage", scopes: "WT", conds: "-", mt: I, plan: service_desk, audit: log, grants: "OW AD SL"}
  - {id: "email.message.read", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: none, grants: "OW AD SA SL"}
  - {id: "email.raw.read", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: security, grants: "OW AD"}
  - {id: "email.quarantine.manage", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: log, grants: "OW AD SA SL"}
  - {id: "email.message.mark", scopes: "WT", conds: "-", mt: I, plan: email_channel, audit: log, grants: "OW AD SA SL"}
```

## 4. `requires` (catalogue 1.10 dependencies for the role editor)

| Atom | Requires |
|---|---|
| `issue.create.on_behalf` | `issue.create` |
| `intake.manage` | `servicedesk.read` |
| `email.message.read` | `issue.read` |
| `email.raw.read` | `email.message.read` |
| `email.quarantine.manage` | `email.message.read`, `comment.create.external` |
| `email.message.mark` | `email.message.read` |

Interview patch P05/PCAT (v0.4): `retention.cleanup` (06), `security.level.*` and `security.default.manage` (02), `rule.manage.team` (06), `instance.*` (01) are owned elsewhere. Access requests: `access.request.create` stays internal-only (customers and guests cannot file, D-perm-12). `customers.show_*` toggles are settings, not atoms, edited with `team.settings.servicedesk.edit` / workspace settings atoms.

## 5. Name mapping (what the data-model file used before reconciliation, for reviewers)

| Earlier name in file 05 | Catalogue atom now used |
|---|---|
| `customer.request.read|create|edit|delete` | `customer_request.read|create|edit|delete`; linking is `customer_request.link` |
| `customer.note.read`, `customer.note.write` | read: `customer.read`; write: `customer.note.manage` (`own_only`) |
| `customer.members.manage` | `customer.org.member.manage` |
| `issue.share` | `issue.share.guest` (01 table `issue_shares`) |
| `issue.visibility.edit` | `issue.visibility.customer.set` |
| `issue.edit` | `issue.update` |
| `issue.comment.external`, `issue.comment.internal.read` | `comment.create.external`, `comment.read.internal` |
| `sla.manage` | `sla.policy.manage` (policies, targets, applicability, pause rules), `sla.escalation.manage` (steps) |
| `sla.override`, `sla.read`, `sla.calendar.manage` | same (existing); plus `sla.recalculate`, `sla.report.read` |
| `canned.use`, `canned.manage.personal`, `canned.manage.shared` | `canned.read`, `canned.manage` (`own_only` = personal) |
| `macro.use`, `macro.manage.personal`, `macro.manage.shared` | `macro.run` (list: `macro.read`), `macro.manage` (`own_only` = personal) |
| `csat.comment.read` | dropped: comment text is readable with `csat.read` |
| `email.domain.manage` | `email.domain.verify` |
| `email.send` | dropped: sending is `comment.create.external` |
| `team.service_desk.manage` | `team.settings.servicedesk.edit` |
| `presence.write` | `servicedesk.presence` |
| `feature.customers`, `feature.sla`, `feature.sla.business_hours`, `feature.email_channel`, `feature.email_channel.custom_domain`, `feature.csat`, `feature.macros`, `feature.service_desk` | entitlement keys `customers`, `sla`, `email_channel`, `csat`, `service_desk`, `canned`; counts are limits (`sla.calendars.max`, `email.custom_domains.max`) in `entitlements` rows |

## 6. F-doc request pass (Nov 17)

No new atoms. The accepted requests use existing atoms: `customer.edit` (link/unlink `customer_projects`), `customer.read`, `customer.health.manage` (`signal_params`), `customer.merge`, `email.template.manage` (`email_templates`), `servicedesk.queue.manage` (`queue_rr_state` strategy), `servicedesk.presence` (`others[]`).
