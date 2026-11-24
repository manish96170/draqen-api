# Addendum F16 (support desk and email channel): permission atoms

Source: `features/F16-support-desk-email.md`. Row format = catalogue section 2 (Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards). Role codes: OW owner, AD admin, DV developer, DL delivery lead, QA, PM, SA support agent, SL support lead, VW viewer, CA customer admin, CU customer user, GU guest.

Totals: **3 new atoms**. Everything else in F16 uses existing atoms (`servicedesk.*`, `macro.*`, `canned.*`, `csat.*`, `email.*`, `intake.manage`, `issue.merge`, `comment.create.*`, `translation.reply_preview`).

## 1. Atom rows

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `servicedesk.queue.assign_others` | Assign a queue ticket to another agent from the queue (bulk or row action); claiming for self stays `servicedesk.queue.claim` | workspace,team | - | internal | `service_desk` | log | POST /v1/tickets/queue/assign; queue row menu |
| `csat.export` | Export CSAT responses (CSV) including customer comments and contact emails | workspace,team | - | internal | `csat` | security | GET /v1/csat/results/export |
| `email.address.test` | Send a test mail and run an inbound self-test for a support address or provider | workspace | - | internal | `email_channel` | log | POST /v1/email/addresses/{id}/test |

## 2. Default grant matrix

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `servicedesk.queue.assign_others` | A | A | · | · | · | · | · | A | · | · | · | · |
| `csat.export` | A | A | · | · | · | · | · | A | · | · | · | · |
| `email.address.test` | A | A | · | · | · | · | · | A | · | · | · | · |

Customer and guest columns are `·` by member-type ceiling (all three atoms are internal-only).

## 3. Machine-readable seed (catalogue section 4 grammar)

```yaml
atoms:
  - { id: servicedesk.queue.assign_others, scopes: [workspace, team], member_types: [internal], plan: service_desk, audit: log, grants: [OW, AD, SL] }
  - { id: csat.export, scopes: [workspace, team], member_types: [internal], plan: csat, audit: security, grants: [OW, AD, SL] }
  - { id: email.address.test, scopes: [workspace], member_types: [internal], plan: email_channel, audit: log, grants: [OW, AD, SL] }
implies:
  servicedesk.queue.assign_others: servicedesk.queue.claim
  csat.export: csat.read
  email.address.test: email.address.manage
```
