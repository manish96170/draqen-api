# Paste log: `triage-home.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `triage-home.yaml` | F09 section 4 | 2026-12-11 | the F09-01 squash commit (draqen-docs source `main` of 2026-12-11, YAML block of about 640 lines, 39 documented operations, 37 pasted, 34 schemas) | not run (F28-U39) | not run (F28-U37) |

## triage-home.yaml (F09-01, 2026-12-11)

Source: `features/F09-triage-my-issues-home.md` section 4 (sections 6 and 10 were read for the permission notes and the row F09-01). The paste is not verbatim: the YAML was regenerated from the source block, not edited by hand. Adaptations:

| Change | Why |
|---|---|
| `x-rate-cost: per-object` became `x-cost: { base: 0, per_item: 1, item_param: first }` (`listTriageQueue`, `listMyIssues`); `x-rate-cost: 20` is `{ base: 20 }` (`getHomeData`), `5` is `{ base: 5 }` (`getNavigation`); the triage mutations are `{ base: 5 }` (section 4: mutation 5); `triageBatch` (5 per item, max 500) is `{ base: 0, per_item: 5, item_param: items }`; every other operation (no figure in the doc) is `{ base: 1 }` | Canonical `x-cost` object. OPEN (owner): the `{ base: 1 }` entries are a proposal. |
| `x-entitlement` is `triage` on the 10 triage operations and `core` elsewhere (as the section 4 table); `triage_rules` (rule action) is not an operation here | Every operation carries the key (F00-U74). |
| `tags` on every operation (`triage`, `my-issues`, `home`, `navigation`, `favorites`); root `x-draqen-stability: designed`; `servers: /v1` and the `/v1` prefix dropped from paths; the fragment `securitySchemes` and `security` not present | The merge requires tags. Designed means no handler exists: the routes generator validates the extensions and emits no route. Remove the marker in the unit that builds the handlers (F09-03 and later). |
| Local `Problem` response and schema, `PageInfo`, the `first`, `after` and `idempotencyKey` parameters removed; refs go to `common.yaml` (`First`, `After`, `IdempotencyKey`, `PageInfo`, `Problem`, and the responses `Unauthorized`, `Forbidden`, `NotFound`, `ValidationFailed` (400 and 422), `EntitlementRequired`, `Conflict`, `RateLimited`). Explicit 401, 403, 429 on every operation; 400 on bodies and queries; 404 on path ids; 402 on the triage operations; 409 and 422 on writes | Explicit references per operation (F28-U02 lint). The source `PageInfo` had `has_previous_page` required; the common one is forward-only. The feature codes (`gate_failed`, `triage_invalid_state`, `triage_disabled`, `triage_restricted`, `limit_reached`, ...) travel in the shared `Problem`, whose `code` is an open string. `triageAccept` 422 uses the shared `ValidationFailed` and the description names `gate_failed`: OPEN (owner) whether to point it at the shared `GateFailed` response instead (the source says "gate_failed or validation_failed"). |
| Schema `IssueSummary` of the source (`issues.yaml#/components/schemas/IssueSummary`) does not exist; `TriageItem.issue`, `TriageResult.issue` and the `MyIssuePage` nodes reference `issues.yaml#/components/schemas/Issue` | The issues fragment defines `Issue` only. OPEN (owner F04): add a slim `IssueSummary` and switch the three references. |
| Renames: parameter `issueId` is `TriageIssueRef` (path `{ref}`, as `issues.yaml`; max 64), `UserRef` is `TriageUserRef`; new `TeamRef` (path `{team_id}`), `FavoriteId`, `FolderId` | Components are one global namespace: `IssueRef` (issues.yaml) and `UserRef` (reviews.yaml) clash (`E_COMPONENT_CLASH`). No path or operationId clash with the fragments on `main`. |
| `x-idempotent: true` and the `Idempotency-Key` parameter on accept, decline, duplicate, batch and the favorite writes (POST and PATCH); snooze, unsnooze and reopen follow the source (snooze takes the key, unsnooze and reopen do not) | The source gives the key to accept, decline, duplicate, snooze and batch; the routes generator defaults POST and PATCH to idempotent, so the favorite writes carry the header (as `views-search.md`). |
| `getNavigation` `If-None-Match` header is bounded (128); the 304 is kept | ETag support of the source. |
| `Problem` of the batch `results[].error` is `common.yaml#/components/schemas/Problem` | Shared type. |
| `PUT /me/home/default` and the home and shell layout writes keep `expected_version` in the body (`minimum: 0`) | As the source (layout mutations use `user_prefs.version`). |
| Bounds added (PR #136 hygiene): `maxLength` on every free string, `maxItems` on every array (lists sized from the doc: 12 widgets, 50 pinned, 20 assignees, 100 batch items, 50 per relation), `maxProperties` on every open object, `minimum: 0` on counts and versions, `widgets` query is a bounded comma list | `contract/triage_home_hygiene_test.go`. `HomeLayoutV1.widgets` `maxItems: 12` and `AcceptRequest` bounds (labels, components 50) are proposals. |
| Source defects: `outcome` enum used the literal `null` (kept as a nullable enum); `TriageItem` `suggestions` is bounded at 20 although always empty at launch | Valid OpenAPI 3.1. |

### Omitted operations (path conflict with another fragment)

| Operation | Why omitted |
|---|---|
| `GET /me/recents` (`listRecents`) and `POST /me/recents` (`touchRecents`), and the schemas `Visit`, `Recent`, `RecentPage` | `views-search.yaml` (F07-U01, branch `lane-C/F07-U01-views-search-contract`) already owns `/me/recents` with `listRecentItems` and `touchRecentItems` (same atom, same 60 s throttle, batch of 50). Both would give `E_PATH_CONFLICT`. OPEN (owner): the F09 doc (section 4, RULE-26, unit F09-12) should point at the F07 operations; the F07 shape uses `items` where the F09 block used `visits`. |

### Permission atoms and entitlements per operation

| Operation(s) | `x-permissions` | Entitlement | Notes kept in the description (conditional atoms the handler checks) |
|---|---|---|---|
| `listTriageQueue` | `triage.queue.read`, `issue.read` (mode `all`) | `triage` | both required |
| `getTriageCount`, `getTriageConfig` | `triage.queue.read` | `triage` | |
| `triageAccept` | `issue.triage`, `field.<key>.edit`, `issue.move_team`, `comment.create.internal`, `comment.create.external` (mode `all`) | `triage` | `field.<key>.edit` per provided field, `issue.move_team` on a team change, `comment.create.internal` or `comment.create.external` with a note |
| `triageDecline` | `issue.triage`, `comment.create.external` (mode `all`) | `triage` | `comment.create.external` when `notify_requester` |
| `triageDuplicate` | `issue.triage`, `issue.relation.manage`, `issue.read` (mode `all`) | `triage` | `issue.read` on the original |
| `triageSnooze`, `triageUnsnooze`, `triageReopen` | `issue.triage` | `triage` | |
| `triageBatch` | `issue.triage`, `field.<key>.edit`, `issue.move_team`, `comment.create.internal`, `comment.create.external`, `issue.relation.manage`, `issue.read` (mode `all`) | `triage` | the atoms of accept, decline and duplicate (snooze needs none more) |
| `listMyIssues`, `getMyIssueCounts`, `getMyIssueState`, `putMyIssueTabState`, `resetMyIssueTabState`, `getHome`, `getHomeData` | `issue.read` | `core` | customers: tabs `created` and `reported` only; home is internal only |
| `putHomeLayout`, `resetHomeLayout`, `putDefaultHome`, `putShellLayout`, `resetShellLayout` | `me.layout.edit` | `core` | |
| `getNavigation` | `me.permissions.read` | `core` | |
| the 6 admin layout operations | `workspace.settings.edit` | `core` | writes and deletes `x-audit: log` (event `setting.updated`) |
| the 8 favorite and folder operations | `me.favorites.manage` | `core` | read of the target |

Owner decision A3 (2026-12-11, the stricter reading of atoms): every operation lists all atoms it can need, and `x-permissions-mode: all` is explicit on the five multi-atom operations (`listTriageQueue`, `triageAccept`, `triageDecline`, `triageDuplicate`, `triageBatch`); no section 4 row is ANY-of, so `any` is not used. CLOSED, replaces the earlier OPEN note on the deferred conditional atoms. The conditional atoms (`field.<key>.edit` per provided field, `issue.move_team` on a team change, the comment atoms with a note or `notify_requester`) are body-dependent, so the stricter `all` is recorded; the handler still narrows by request, a known over-restriction to revisit when the authorisation wiring reads the mode. `triageDuplicate` gained `issue.read` (the original). `contract/triage_home_hygiene_test.go` pins the atom counts and requires `all` on multi-atom lists. No operation uses the comment form, so no `catalogue_firstatom_*_test.go` list changes.

Not done (OPEN):
- OPEN (non-blocking, waived by owner, 2026-12-11): mock-server coverage ("mock server serves every path" of the row F09-01), tracked in F26-U29 (draqen-ui). No `draqen-ui/mocks/f09/*.json` and no `contract/examples/triage-home` here.
- No Go or TS stubs (no stub generator exists, see `PASTE-LOG/issues.md`).
- `redocly lint` was not run (not in the repo tooling).
- The F07-U01 branch (not on `main` yet) was merged locally into this one for a throwaway check: `contract merge --check` and the contract and merge tests passed with no path, operationId or component clash. Re-run after F07-U01 lands.
