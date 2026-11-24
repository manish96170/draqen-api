# Addendum F09 (triage, my issues, home, navigation): permission atoms missing from `catalogs/permissions.md`

Source: `features/F09-triage-my-issues-home.md` section 6 (R12). Row format = catalogue section 2; role codes OW AD DV DL QA PM SA SL VW CA CU GU.

## 1. Atom rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `triage.queue.read` | See a team's triage queue, its count badge and triage config (acting needs `issue.triage`) | workspace,team | - | internal | `core` | none | GET /v1/teams/{team}/triage, /count, /config; Triage tab and sidebar badge |

## 2. Default grant matrix
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `triage.queue.read` | A | A | A | A | A | A | A | A | A | · | · | · |

## 3. Machine-readable seed (catalogue section 4 grammar)
```yaml
  - {id: "triage.queue.read", scopes: "WT", conds: "-", mt: I, plan: core, audit: none, grants: "OW AD DV DL QA PM SA SL VW"}
```

## 4. `requires`
```yaml
  "triage.queue.read": ["issue.read"]
  "issue.triage": ["triage.queue.read"]
```
Note: `issue.triage` already requires `issue.transition` in the catalogue; this adds the queue read as a second dependency so a custom role cannot act on a queue it cannot see.

## 5. Traceability (catalogue 6.1 / 6.2 rows to extend)
| Action or control | Atoms |
|---|---|
| Triage tab and count badge (shell team tree, `G T`) | `triage.queue.read`, `issue.read` |
| Triage keys `1` `2` `3` `H`, reopen | `issue.triage` (+ `issue.relation.manage` for duplicate, `comment.create.external` for notify, `issue.move_team` for team change) |
| Customise sidebar, Home layout, default home | `me.layout.edit` |
| Admin default shell/home layout and locks | `workspace.settings.edit` |
