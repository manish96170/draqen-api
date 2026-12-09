# Addendum M01: permission atoms and plan key from the issue menu pass (batch 33, Dec 2 2026)

Status: **proposal awaiting owner** (W1B7-P1). Source: `ui/issue-context-menu.md` section 7, `features/F04` 4.13, `features/F10` (convert), `features/F17` (reminders), `ui/issue-list-surfaces.md` 6. Checked against `catalogs/permissions.merged.md` on Dec 2: `me.reminders.manage`, `issue.clone`, `issue.convert` and the plan key `view_insights` do not exist. Reminders previously borrowed `me.favorites.manage` (base catalogue description "Favorites, recents, reminders"); from now on that atom guards favorites, favorite folders and recents only. The base description text is left as it is (the catalogue base is frozen) and this addendum is the correction of record.

## M01.1 Catalogue rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `me.reminders.manage` | Set, replace, cancel and list own issue reminders (BASELINE, internal members) | workspace | - | internal | `core` | none | PUT and DELETE /v1/issues/{id}/reminder, GET /v1/me/reminders; Remind me menu, `Shift+H` |
| `issue.clone` | Make a copy of an issue (optionally with sub-issues, attachment references and comments) | issue_type,project,team,workspace | - | internal | `core` | log | POST /v1/issues/{ref}/clone; Make a copy... menu item |
| `issue.convert` | Convert an issue into a project (after the first release); also needs `project.create` and `issue.archive` | team,workspace | - | internal | `core` | log | POST /v1/issues/{ref}/convert-to-project; Convert to > Project... |

Plan key registration (entitlement key not in `permissions.md` 1.7):
| Key | Min plan | Source or note |
|---|---|---|
| `view_insights` | Plus | batch 33 proposal W1B7-I1 (view insights side panel and endpoint `POST /v1/issue-views/insights`); the flag `features.issueInsights` must also be on; after the first release |

## M01.2 Default grants for the 12 built-in roles
`me.reminders.manage` is baseline for internal roles (Viewer included: reminders are personal). `issue.clone` and `issue.convert` follow `issue.create` and `project.create` for internal roles.
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `me.reminders.manage` | A | A | A | A | A | A | A | A | A | · | · | · |
| `issue.clone` | A | A | A | A | A | A | A | A | · | · | · | · |
| `issue.convert` | A | A | A | A | A | A | A | A | · | · | · | · |

## M01.3 Machine-readable seed
```yaml
  - {id: "me.reminders.manage", scopes: "W", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD DV DL QA PM SA SL VW", baseline: true}
  - {id: "issue.clone", scopes: "ITPW", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DV DL QA PM SA SL"}
  - {id: "issue.convert", scopes: "TW", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD DV DL QA PM SA SL"}
```
Dependencies (`Atom | Requires`):
| Atom | Requires |
|---|---|
| `me.reminders.manage` | `issue.read` |
| `issue.clone` | `issue.read`, `issue.create` |
| `issue.convert` | `issue.read`, `project.create`, `issue.archive` |

## M01.4 Notes
- The three flags `issues.clone.enabled` (default on), `issues.convert_project.enabled` (default off) and `features.issueInsights` (default off) are setting or feature keys, not atoms.
- Customers and guests have no reminder atom: the customer portal has no reminders (`ui/inbox.md`), so no customer flow loses a feature. Custom roles that granted `me.favorites.manage` for reminders must grant `me.reminders.manage` (documented in F28 contract notes).
- No atom was added for favorite folders, insights reads, Drafts, copy actions, `Remind me` presets, Mark as, Create related, Open in or the saved-view menu items: each uses an existing atom (`ui/issue-context-menu.md` section 3, `ui/issue-list-surfaces.md` 7).
