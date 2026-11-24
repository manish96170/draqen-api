# Addendum Z6: permission atoms for the multi-company deployment (Nov 20, ADR-013)

Source: `multi-company-deployment.md`, `features/F25` section 16, `data-model/06` section 30. Checked against `catalogs/permissions.merged.md` and addenda up to Z5 on Nov 20: the atoms below do not exist yet. Existing and reused unchanged: `instance.console.access`, `instance.workspace.manage` (create/suspend), `instance.account.ban|unban`, `instance.plan.assign`, `instance.settings.manage`, `instance.health.read`, `instance.audit.read`, `export.workspace`, `workspace.delete`, `elevation.*`.

**Instance atoms are not role-grantable.** All 14 instance atoms are held by the superadmin tier. Operators (`instance_admins.tier='operator'`) receive a subset through `instance_operator_scopes` (06 30.8); the atoms `instance.operator.manage`, `instance.tenant.support_access.cosign`, `instance.tenant.delete` can never be placed in an operator's scope (trigger T6) and neither can the existing ban, plan, licence, voucher and user atoms.

## Z6.1 Catalogue rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `instance.tenant.provision` | Create a company (workspace) with a placement (tier, region, ring, blueprint, plan); instance scope, not role-grantable | instance | - | internal | `instance_admin` | security | POST /v1/instance/companies; Instance console > Companies > Create |
| `instance.tenant.placement.manage` | Change ring and lane, read placement details of companies in scope | instance | - | internal | `instance_admin` | security | PATCH /v1/instance/companies/{id}/ring; Company > Placement |
| `instance.tenant.database.manage` | Register, drain and retire databases that can host companies (`accepting_new`, status); references only, never secrets | instance | - | internal | `instance_admin` | security | /v1/instance/databases; Fleet > Databases |
| `instance.tenant.move` | Plan, approve (second admin for silo), cut over, abort and roll back a tier or database move | instance | - | internal | `instance_admin` | security | /v1/instance/companies/{id}/moves; Company > Placement > Move |
| `instance.tenant.limits.manage` | Edit per-company limits (rate, concurrency, jobs, storage, DB size) | instance | - | internal | `instance_admin` | security | PATCH /v1/instance/companies/{id}/limits; Company > Limits |
| `instance.tenant.killswitch.manage` | Set per-company kill switches (writes, webhooks, email, rules, imports, exports, AI, push); reason required | instance | - | internal | `instance_admin` | security | PUT /v1/instance/companies/{id}/kill-switches; Company > Limits |
| `instance.tenant.export` | Start an operator-side export of a company (needs an active read support grant with consent) | instance | - | internal | `instance_admin` | security | POST /v1/instance/companies/{id}/export |
| `instance.tenant.delete` | Execute deletion after the grace window (purge, key shredding); superadmin only | instance | - | internal | `instance_admin` | security | POST /v1/instance/companies/{id}/delete |
| `instance.tenant.restore` | Restore one company (rows, copy, swap) from a side instance | instance | - | internal | `instance_admin` | security | POST /v1/instance/companies/{id}/restore |
| `instance.tenant.support_access.request` | Request a support access grant on a company; never grants content access by itself | instance | - | internal | `instance_admin` | security | POST /v1/instance/companies/{id}/support-access |
| `instance.tenant.support_access.cosign` | Co-sign an emergency support grant (only where the company's placement policy is `operator_emergency`) | instance | - | internal | `instance_admin` | security | POST /v1/instance/support-access/{gid}/cosign |
| `instance.fleet.read` | Read placements, databases, schema heads, fleet migration runs and skew reports | instance | - | internal | `instance_admin` | none | GET /v1/instance/fleet*, /v1/instance/databases; Health > Fleet |
| `instance.fleet.migrate` | Plan, start, halt and resume fleet migration runs | instance | - | internal | `instance_admin` | security | POST /v1/instance/fleet/runs; Health > Fleet |
| `instance.operator.manage` | Create operators, set tier and scopes (superadmin only) | instance | - | internal | `instance_admin` | security | /v1/instance/operators; Instance console > Operators |
| `workspace.support_access.manage` | Company side: approve, deny, create and revoke support access grants for operators | workspace | - | internal | `core` | security | /v1/workspace/support-access; Admin > Workspace security > Support access |
| `workspace.placement.read` | Read the company's hosting facts (tier, region, ring, support access policy), never database names | workspace | - | internal | `core` | none | GET /v1/workspace/placement; Admin > Workspace > Hosting |

## Z6.2 Default grants for the 12 built-in roles
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `instance.tenant.provision` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.placement.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.database.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.move` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.limits.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.killswitch.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.export` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.delete` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.restore` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.support_access.request` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.tenant.support_access.cosign` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.fleet.read` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.fleet.migrate` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.operator.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `workspace.support_access.manage` | A | · | · | · | · | · | · | · | · | · | · | · |
| `workspace.placement.read` | A | A | · | · | · | · | · | · | · | · | · | · |

Admins do not hold `workspace.support_access.manage` by default (an Owner may delegate it through a custom role). Customer and guest columns are `·` by member-type ceiling (internal-only atoms).

## Z6.3 Machine-readable seed
```yaml
  - {id: "instance.tenant.provision", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.placement.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.database.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.move", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.limits.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.killswitch.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.export", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.delete", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.restore", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.support_access.request", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.tenant.support_access.cosign", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.fleet.read", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: none, grants: "-", instance: true}
  - {id: "instance.fleet.migrate", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.operator.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "workspace.support_access.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW"}
  - {id: "workspace.placement.read", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD"}
```
Dependencies: `"instance.tenant.provision": ["instance.console.access"]`, `"instance.tenant.placement.manage": ["instance.console.access"]`, `"instance.tenant.database.manage": ["instance.console.access", "instance.fleet.read"]`, `"instance.tenant.move": ["instance.console.access", "instance.fleet.read"]`, `"instance.tenant.limits.manage": ["instance.console.access"]`, `"instance.tenant.killswitch.manage": ["instance.console.access"]`, `"instance.tenant.export": ["instance.console.access"]`, `"instance.tenant.delete": ["instance.console.access"]`, `"instance.tenant.restore": ["instance.console.access"]`, `"instance.tenant.support_access.request": ["instance.console.access"]`, `"instance.tenant.support_access.cosign": ["instance.console.access"]`, `"instance.fleet.read": ["instance.console.access"]`, `"instance.fleet.migrate": ["instance.console.access", "instance.fleet.read"]`, `"instance.operator.manage": ["instance.console.access"]`, `"workspace.support_access.manage": ["workspace.read"]`, `"workspace.placement.read": ["workspace.read"]`.

## Z6.4 Notes
- The actor type `support` (support session of an operator with a grant) uses a fixed role template `support_access` whose atoms depend on the grant level; it is not a row of the 12 built-in roles and appears in no blueprint. Request to 01: add `support` to the `app.actor_type` vocabulary (S9).
- Splitting operators from the superadmin is a list change in `instance_operator_scopes`, not a schema change (same principle as 01 3.28).
