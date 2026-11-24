# Addendum 01: permission atoms added by `data-model/01-identity-access.md`

Additions to `catalogs/permissions.md` (reconciliation R12). Seven atoms (interview patch P01 adds none, see section F); every other atom named in the identity file already exists in the catalogue (the v0.3 draft names were mapped to catalogue names, see 01 section 6.2). Role codes: OW AD DV DL QA PM SA SL VW CA CU GU. Entitlement keys used exist in catalogue 1.7 except `cross_company` (proposed new key, Enterprise; registry contribution in 01 section 12).

## A. Catalogue rows (extend section 2)

### Members, roles, groups, realms, security, access tools (extends 2.17)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `member.update` | Edit another member's workspace profile data: title, expiry (contractors), customer organisation link, cross-company organisation; unlink an auth identity | workspace | - | internal | `core` | security | PATCH /v1/members/{id}; Members > edit |
| `member.merge` | Merge a placeholder or duplicate user into another user (runs `identity.reassign_user` in mode `merge`) | workspace | - | internal | `core` | security | POST /v1/members/{id}/merge |
| `session.revoke.any` | List and revoke sessions and devices of any member | workspace | - | internal | `core` | security | GET /v1/members/{id}/sessions, DELETE /v1/sessions/{id} |
| `elevation.use` | **Request** a temporary elevation for myself into a role listed as eligible by the security policy (`security_policy.elevation.eligible`); it is **always** granted by an `elevation.grant` holder (admin approval, no self-elevation, D-perm-11) | workspace,team,project | - | internal | `access_tools` | security | POST /v1/elevations (self); Profile menu "Elevate access" |

### Issue sharing (extends 2.1)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `issue.share.customer` | Share one issue with a customer user or a whole customer organisation (`issue_shares`, level view/comment/edit, optional expiry); Customer admin may share only inside the own organisation | workspace,team,project,customer | same_customer | internal/customer | `customers` | security | POST /v1/issues/{id}/shares customer_id or user_id of a customer; Share dialog |

### Organizations (new group, extends 2.16 or 2.18; cross-company mode only)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `organization.read` | List organisations (companies) linked to this workspace and their members and teams | workspace | - | internal | `cross_company` | none | GET /v1/organizations |
| `organization.manage` | Link or unlink organisations, assign members and teams to an organisation | workspace | - | internal | `cross_company` | security | POST/PATCH /v1/organizations |

## B. Default grants (extend section 3)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `member.update` | A | A | · | · | · | · | · | · | · | · | · | · |
| `member.merge` | A | A | · | · | · | · | · | · | · | · | · | · |
| `session.revoke.any` | A | A | · | · | · | · | · | · | · | · | · | · |
| `elevation.use` | · | A | A | A | A | A | A | A | A | · | · | · |
| `issue.share.customer` | A | A | · | · | · | · | A | A | · | C:c | · | · |
| `organization.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `organization.manage` | A | · | · | · | · | · | · | · | · | · | · | · |

Notes: Owner does not need `elevation.use` (already at the top; the Owner row is `·` to keep the role audit report clean). Elevation never lifts a member type ceiling: `elevation.use` is internal-only and customers cannot be elevated.

## C. Requires (extends 1.10)
```yaml
  "member.update": ["member.read"]
  "member.merge": ["member.update"]
  "session.revoke.any": ["member.read"]
  "elevation.use": []
  "issue.share.customer": ["issue.read"]
  "organization.read": ["member.read"]
  "organization.manage": ["organization.read"]
```

## D. YAML seed rows (extends section 4)
```yaml
group: access
atoms:
  - {id: "member.update", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "member.merge", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "session.revoke.any", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
  - {id: "elevation.use", scopes: "WTP", conds: "-", mt: I, plan: access_tools, audit: security, grants: "AD DV DL QA PM SA SL VW"}
  - {id: "organization.read", scopes: "W", conds: "-", mt: I, plan: cross_company, audit: none, grants: "OW AD"}
  - {id: "organization.manage", scopes: "W", conds: "-", mt: I, plan: cross_company, audit: security, grants: "OW"}
group: issues
atoms:
  - {id: "issue.share.customer", scopes: "WTPC", conds: "c", mt: IC, plan: customers, audit: security, grants: "OW AD SA SL CA~c"}
```

## E. Traceability (extends section 6)
| UI action | Atom |
|---|---|
| Edit a member's title, expiry or organisation in Admin > Members | `member.update` |
| Merge a placeholder user into a real member (Admin > Import placeholders, Members) | `member.merge` |
| Sign a member out of a device from the admin members panel | `session.revoke.any` |
| "Elevate access" in the profile menu | `elevation.use` |
| Share an issue with a customer user or customer organisation (Share dialog) | `issue.share.customer` |
| Admin > Organisations (cross-company mode) | `organization.read`, `organization.manage` |

## F. Interview patch P01 (v0.5, Nov 17): no new atoms, grant overrides, ownership

**New atoms: none in 01.** Checked against `catalogs/permissions.md` and addenda 01 to 06 on Nov 17:
- Exist already: `instance.console.access`, `instance.workspace.manage`, `instance.settings.manage`, `instance.plan.assign`, `instance.license.manage`, `instance.health.read`, `instance.user.manage`, `instance.audit.read` (2.18). The patch's `instance.config.manage` is **not** created: `instance.settings.manage` is that capability (06 addendum already maps draft `instance.config.*` to it).
- Owned elsewhere (not re-registered): `security.level.read|manage|assign|override`, `security.default.manage`, `security.audit.read` (02); `instance.voucher.manage`, `retention.cleanup`, `rule.manage.team` (06; `rule.manage.team` is also required by 01 4.2 gate 2b, see below).

**Default-grant overrides of the catalogue matrix (answers D-perm-1, 5, 6, 10, 11, 12, 13; the integrator must apply them to `catalogs/permissions.md` section 3 and the YAML seed):**
| Atom | Catalogue today | Required default (OW AD DV DL QA PM SA SL VW CA CU GU) |
|---|---|---|
| `issue.delete` | OW AD DL PM SL, DV QA SA `C:o` | A A · A · · · · · · · · (Owner, Admin, Developer lead only; others archive) |
| `issue.archive` | A A A A A A A A · · · · | unchanged (all internal roles except Viewer) |
| `issue.purge` | OW AD | unchanged (Admin and Owner only) |
| `issue.restore` | A for all internal except VW | unchanged |
| `export.view` | OW AD DL PM SL VW | A A · A · A · A · · · · (Viewer removed; Developer lead, PM, Support lead, Admin, Owner) |
| `export.workspace` | OW AD | unchanged (Owner and Admin) |
| `access.request.create` | A for all internal | unchanged; customers and guests have no cell (D-perm-12) |
| `elevation.use` | request or take | request only; grant needs `elevation.grant` (OW AD) |
| `rule.create|edit|delete|publish|enable` for DL and SL | `C:o` | cells move to `rule.manage.team` (below): DL and SL keep `rule.read|test|run.read|template.use` |
| `rule.manage.team` | missing | DL `A`, SL `A`, scope team, **effective only when team setting `rules.leads_can_manage` is true** (default false, 03); OW AD keep plain `rule.*` at workspace/team/project scope |

`rule.manage.team` row proposal for 06's addendum (06 owns the registration, 01 consumes it): scopes team; member types internal; plan `rules`; audit log; guard `POST|PATCH|DELETE /v1/rules` with `scope=team`; requires `rule.read`; **setting gate** `rules.leads_can_manage`.

**Atom semantics changed by answers:** deny always wins (catalogue 1.5 step 8, D-perm-1 answered); guests' share levels are `view|comment|edit` only (D-perm-5); view-as is the intersection (D-identity-3).
