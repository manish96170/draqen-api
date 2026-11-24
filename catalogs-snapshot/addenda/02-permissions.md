# Addendum: permission atoms from domain 02 (issues-core)

Additions to `catalogs/permissions.md` (reconciliation R12). Two atoms (Nov 16) plus six S1 atoms (Nov 17, below). Every other atom named in `data-model/02-issues-core.md` already exists in the catalogue. Role codes: OW AD DV DL QA PM SA SL VW CA CU GU.

## A. Catalogue rows (extend section 2)

### Comments (extends 2.2)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `comment.visibility.override` | Move an external comment back to internal even after a customer has seen it (`exposed_at` set); always audited with a reason, writes `comment.visibility_changed` with `override=true` | workspace | - | internal | `core` | security | PATCH /v1/comments/{id} visibility with `override=true`; comment menu "Make internal anyway" |

### Issue configuration (extends 2.5 or 2.7)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `resolution.manage` | Create, rename, reorder and archive resolutions and triage decline reasons | workspace | - | internal | `core` | log | POST/PATCH /v1/resolutions; Admin > Issues > Resolutions |

## B. Default grants (extends section 3)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `comment.visibility.override` | A | A | · | · | · | · | · | · | · | · | · | · |
| `resolution.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

## C. Requires (extends 1.10)
```yaml
  "comment.visibility.override": ["comment.visibility.change"]
  "resolution.manage": []
```

## D. YAML seed rows (extends section 4)
```yaml
group: issues
atoms:
  - {id: "comment.visibility.override", scopes: "W", conds: "-", mt: I, plan: core, audit: security, grants: "OW AD"}
group: classification
atoms:
  - {id: "resolution.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}
```

## E. Traceability (extends section 6.3 issue-detail)
| UI action | Atom |
|---|---|
| Make an already-seen external comment internal again (admin override with reason) | `comment.visibility.override` |
| Edit the resolutions list in admin | `resolution.manage` |

---
# Nov 17 additions (interview patches P02/PCAT: S1 issue security levels)

Checked against `catalogs/permissions.md` (the only security text there is decision D-perm-15, now superseded by the 98 answers) and addenda 01 to 06: none of the six atoms exists; addenda 01, 03 and 04 refer to them as owned by 02. Member-type ceiling for all six: **internal** (customers and guests never manage, assign or override levels, S1 section 5). Plan entitlement `security_levels` (proposed min plan Plus, D-issues-17; to be added to 06's entitlement registry; a lapsed plan blocks management only, enforcement continues).

## F. Catalogue rows (new group `security`, extends section 2, after 2.17)

### Issue security levels (`security`, 6 atoms)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `security.level.read` | List security levels, see their members, owners, default rules and the "who can see this level" preview (level members and owners see only their own levels through the owner shortcut) | workspace | - | internal | `security_levels` | log | GET /v1/security-levels, /{id}/members, /{id}/preview; Admin > Issue security levels |
| `security.level.manage` | Create, edit, archive levels; set owners; add and remove members of any level (level owners may edit members of their own level without this atom, service rule `may_manage_members`) | workspace | - | internal | `security_levels` | security | POST/PATCH/DELETE /v1/security-levels, /{id}/members, /{id}/owners |
| `security.level.assign` | Put an issue into a level, change it, or take it out (single, bulk, with cascade to sub-issues); also required to merge issues of different levels and to import or sync a lower restriction | workspace | - | internal | `security_levels` | security | PATCH /v1/issues/{id} `security_level_id`; bulk set level; issue sidebar chip |
| `security.level.override` | See every level (predicate bypass) for audit; Owners always, other holders (Admin) only while setting `security.admins_see_all` is true, never in view-as; every use that exposes a row is audited as `security.override_used` | workspace | - | internal | `security_levels` | security | Predicate parameter `$sec_override` (01 4.4 L1b); no endpoint |
| `security.default.manage` | Create, change, remove default-level rules per team, project and issue type | workspace | - | internal | `security_levels` | security | PUT/DELETE /v1/security-levels/defaults; Admin > Issue security levels > Defaults |
| `security.audit.read` | Read security access audit: `security.override_used`, `security.access_denied_probe`, level and member changes, with filters | workspace | - | internal | `security_levels` | log | GET /v1/audit?category=security; Admin > Issue security levels > Access log |

Runtime rules that are not atoms: (1) *owner shortcut*: `may_manage_members(level) = Can(security.level.manage) OR actor is an owner (user or group member) of that level`; owners can read that level's members and preview but cannot rename, archive or assign issues; (2) *Admin gate*: `security.level.override` held through a role other than `owner` is effective only if `security.admins_see_all` is true (setting 03); (3) a user who is not a member of a level never learns it exists (the level picker, filter values and API lists return only levels the actor is a member of, or all for `security.level.read`/override holders).

## G. Default grants (extends section 3, new table 3.18)

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `security.level.read` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security.level.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security.level.assign` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security.level.override` | A | A* | · | · | · | · | · | · | · | · | · | · |
| `security.default.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `security.audit.read` | A | A | · | · | · | · | · | · | · | · | · | · |

`A*` = granted, but effective only while `security.admins_see_all` is true (default true; when false only the Owner overrides and Admins need level membership, per the 98 batch 6 answer). No role is ever granted these atoms for customers or guests (ceiling).

Delete and archive defaults (P02.2, from P01.4 / D-perm-13): catalogue 3.3 rows are superseded by addendum 01 section on `issue.delete` and agree with it: `issue.archive` all internal roles except Viewer (unchanged); `issue.delete` Owner, Admin, Developer lead only (others archive); `issue.purge` Owner and Admin only; the 30-day trash and 24 h undo are settings (`issues.trash_retention_days`, `issues.undo_window_hours`), not atoms. This addendum does not define a second row to avoid two sources; 01 owns the grants. `retention.cleanup` (marking files `not_important`, previewing and running the purge) is owned by 06 (P06.5); `file.importance_changed` is audited with it.

## H. Requires (extends 1.10)
```yaml
  "security.level.read": []
  "security.level.manage": ["security.level.read"]
  "security.level.assign": ["security.level.read", "issue.update"]
  "security.level.override": ["security.level.read"]
  "security.default.manage": ["security.level.read"]
  "security.audit.read": []
```

## I. YAML seed rows (extends section 4)
```yaml
group: security
atoms:
  - {id: "security.level.read",     scopes: "W", conds: "-", mt: I, plan: security_levels, audit: log,      grants: "OW AD"}
  - {id: "security.level.manage",   scopes: "W", conds: "-", mt: I, plan: security_levels, audit: security, grants: "OW AD"}
  - {id: "security.level.assign",   scopes: "W", conds: "-", mt: I, plan: security_levels, audit: security, grants: "OW AD"}
  - {id: "security.level.override", scopes: "W", conds: "-", mt: I, plan: security_levels, audit: security, grants: "OW AD", gate: "setting:security.admins_see_all unless role=owner"}
  - {id: "security.default.manage", scopes: "W", conds: "-", mt: I, plan: security_levels, audit: security, grants: "OW AD"}
  - {id: "security.audit.read",     scopes: "W", conds: "-", mt: I, plan: security_levels, audit: log,      grants: "OW AD"}
```

## J. Traceability (extends section 6.3)
| UI action | Atom |
|---|---|
| Open Admin > Issue security levels (list, members, preview "who can see this level") | `security.level.read` |
| Create, rename, archive a level; edit owners; add or remove members | `security.level.manage` (or level owner for members) |
| Set, change or remove the lock chip on an issue; bulk set level; cascade to sub-issues | `security.level.assign` (+ `issue.update`) |
| See all levels while auditing (Owner, Admin with setting on) | `security.level.override` |
| Default level per team, project or type; create dialog shows the default | `security.default.manage` |
| Security access log (override and probe events) | `security.audit.read` |
