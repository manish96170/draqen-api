# Paste log: `planning-cycles-releases.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `planning-cycles-releases.yaml` | F11 section 4 | 2026-12-11 | the F11-19 contract paste commit (draqen-docs source `main` of 2026-12-11, YAML block of about 870 lines, 33 documented operations, 33 pasted, 51 schemas) | not run (F28-U39) | not run (F28-U37) |

## planning-cycles-releases.yaml (F11-19, 2026-12-11)

Source: `features/F11-cycles-releases.md` section 4 (section 6 was read for the permission and audit notes, section 10 for the row F11-19). The paste is not verbatim: the YAML was regenerated from the source block, not edited by hand. Adaptations:

| Change | Why |
|---|---|
| `x-permission: a` became `x-permissions: [a]`; `x-rate-limit-cost` became `x-cost`: `"1 per object"` is `{ base: 0, per_item: 1, item_param: first }`, a number n is `{ base: n }`, no figure is `{ base: 1 }` | Canonical `x-cost` object. OPEN (owner): every operation without a figure in the source is `{ base: 1 }` (a proposal), and so is the per-item reading of `"1 per object"`. |
| `x-entitlement` is `core` on the 14 cycle operations, `versions` on the 7 version operations and `releases` on the 12 release operations (`/releases` paths), as in the source | The catalogue (`permissions.merged.yaml`) registers `releases` and `releases.max_pipelines`; used in the 402 extensions of `createRelease`. |
| `tags` on every operation (`cycles`, `versions`, `releases`); root `x-draqen-stability: designed`; `servers: /v1` and the `/v1` prefix dropped from paths; no fragment `security` | The merge requires tags. Designed means no handler exists: remove the marker in the unit that builds the handlers. |
| `x-audit` added on writes from section 6: `log` for the cycle, version and release writes, `security` for publish, unpublish and announce | Audit column of the permission table. |
| Local problem responses replaced by `common.yaml` responses (`Unauthorized`, `Forbidden`, `NotFound`, `ValidationFailed` for 400 and 422, `EntitlementRequired`, `Conflict`, `RateLimited`). Explicit 401, 403, 429 on every operation; 400 on bodies and queries; 404 on path ids; 402 on the version and release operations; 409 and 422 on writes. The feature codes (`cycle_overlap`, `cycles_disabled`, `cycle_started`, `cycle_has_issues`, `undo_expired`, `nothing_to_undo`, `version_name_taken`, `release_published`, `release_exists`, `slug_taken`, `not_published`, `notes_empty`) are named in the operation descriptions | Explicit references per operation. They travel in the shared `Problem`, whose `code` is an open string. |
| `first`, `after`, `count`, `include_archived` and the idempotency header use the shared parameters; path ids use `common.yaml` `Id`; `PageInfo` is the common one (forward only) | No local copies. `previewCycleCompletion` keeps its own `first` (default 250). |
| Every POST, PUT and PATCH carries `x-idempotent: true` and the `Idempotency-Key` header | Section 4 says writes accept the key and the generator defaults to idempotent writes. `If-Match` is not pasted: `expected_version` in the body only (as the F09 paste). |
| Renames (components are one global namespace): `Version` is `PlanningVersion` (clash with `platform.yaml`), `VersionPage` is `PlanningVersionPage` (`workflow.yaml`), `JobRef` is `PlanningJobRef` (`identity.yaml` has another `JobRef`, `{success, job_id, status_url}`), `PublishRequest`, `PublishResult` are `ReleasePublishRequest`, `ReleasePublishResult` (`identity.yaml`), `RichText` is `ReleaseRichText` (`issues.yaml` has another with `expected_etag`). Other generic names got a `Cycle`, `Release` or `Version` prefix (`CompleteRequest`, `CapacityPut`, `Notes`, `GenerateRequest`, ...), and `CycleAction` is `CycleRolloverAction`. OperationId `getVersion` is `getPlanningVersion` (`platform.yaml` owns `getVersion`) | `E_COMPONENT_CLASH` and `E_OPERATION_ID_DUPLICATE`. OPEN (owner): `PlanningJobRef` and `ReleaseRichText` could be unified with the identity `JobRef` and issues `RichText` (the F11 job reference has `id` and `kind`, and `json` is required in the F11 rich text). No path clash with any fragment on `main`. |
| Bounds added (PR #136 hygiene): `maxLength` on every free string (names 120, titles 200, descriptions 4000, text 200000 as `RichText` of issues, others 200), `maxItems` on every array, `maxProperties` on open objects (rich text root 16, `by_status` 100), `minimum: 0` on every integer and number, query arrays `maxItems: 4`, `filter` query `maxLength: 8192` | `contract/planning_cycles_releases_hygiene_test.go`. The numeric limits are proposals. |
| Descriptions added for rules the source puts in prose or in section 6: the `own_only` condition of `putCycleCapacity`, the two atoms of `updateVersion`, the `share_links` entitlement and the link creator atom of `publishReleaseNotes`, the 402 extensions of `createRelease` | The atom lists keep one atom (see below). |

### Permission atoms and entitlements per operation

| Operation(s) | `x-permissions` | Entitlement | Notes kept in the description |
|---|---|---|---|
| `listCycles`, `getCycle`, `getCycleSnapshots`, `getTeamCycleStats`, `getCycleCapacity`, `getCycleReview` | `cycle.read` | `core` | cycles are never customer visible |
| `createCycle`, `updateCycle`, `deleteCycle` | `cycle.manage` | `core` | |
| `previewCycleCompletion`, `completeCycle`, `undoCycleCompletion` | `cycle.complete` | `core` | |
| `putCycleCapacity` | `cycle.capacity.edit` | `core` | `own_only` condition |
| `patchCycleReview` | `cycle.review.edit`, `doc.create` (mode `all`) | `core` | `ensure=true` creates the review document (`documents.CreateInScope`, F12 4.2 `doc.create`); body edits use `doc.edit` on the document |
| `listVersions`, `getPlanningVersion` | `version.read` | `versions` | |
| `createVersion`, `deleteVersion` | `version.manage` | `versions` | |
| `updateVersion`, `moveUnresolvedIssues` | `release.manage` | `versions` | `updateVersion` metadata edits are `version.manage` in section 6 |
| `listVersionIssues` | `release.read` | `versions` | |
| `listReleases`, `getRelease`, `getPipelineUsage`, `getReleaseNotes` | `release.read` | `releases` | |
| `createRelease`, `updateRelease`, `deleteRelease`, `putReleaseNotes`, `generateReleaseNotes` | `release.manage` | `releases` | `createRelease` also counts toward `releases.max_pipelines` |
| `publishReleaseNotes`, `unpublishReleaseNotes`, `announceReleaseNotes` | `release.notes.publish` | `releases` | `share_links` for audience `link` |

Atoms (2026-12-11, owner decision A3, stricter reading; replaces the deferred conditional atoms OPEN note): every atom an operation can need is listed (also `patchCycleReview` `[cycle.review.edit, doc.create]`, `all`). No section 4 or 6 row is an ANY-of list, so the multi-atom operations use `x-permissions-mode: all`: `updateVersion` `[version.manage, release.manage]` (rename and date edits need `version.manage`, a state change or `move_unresolved_to` needs `release.manage`; the doc is silent on ANY, so `all`, the handler narrows by body field) and `publishReleaseNotes` `[release.notes.publish, doc.share_link.manage]` (`doc.share_link.manage` only for audience `link`, together with the `share_links` entitlement). `putCycleCapacity` keeps `[cycle.capacity.edit]`: `own_only` is a condition of that atom in the catalogue, not a second atom; the description says so. No `catalogue_firstatom_f11_test.go` exists, so no registry file was removed. `contract/permmode_planning_test.go` pins atoms and mode of these three operations.
OPEN (non-blocking, waived by owner): mock-server coverage, tracked in F26-U29 (draqen-ui).

### Omitted operations

None. All 33 documented operations are pasted and none has a path or operationId conflict (the `getVersion` clash is solved by the rename above).

Not done (OPEN):
- No handler contract tests (`internal/cycles`, `internal/releases`) and no `testdata/f11/*.json` fixtures (separate parts of F11-19); no mock server fixtures in `draqen-ui`; no `contract/examples/planning-cycles-releases`.
- No Go or TS stubs (no stub generator exists, see `PASTE-LOG/issues.md`). `redocly lint` was not run (not in the repo tooling).
- The F07-U01 and F09-01 branches (not on `main` yet) were merged into a throwaway scratch branch with this fragment: `contract merge --check`, `dq gen --check` and the contract and tool tests passed with no path, operationId or component clash. Re-run after they land.

## Version operations split into planning-versions.yaml (F11-11, 2026-12-12)

| Change | Why |
|---|---|
| `listVersions`, `createVersion`, `getPlanningVersion`, `updateVersion`, `deleteVersion`, `listVersionIssues` and the schemas `PlanningVersionState`, `PlanningVersionScopeType`, `PlanningVersion`, `PlanningVersionResult`, `PlanningVersionPage`, `PlanningVersionCreate`, `PlanningVersionPatch`, `PlanningVersionIssuesPage` moved to `planning-versions.yaml` (no `x-draqen-stability: designed` marker). `planning-cycles-releases.yaml` keeps the other 27 operations, still designed, and `moveUnresolvedIssues` (F11-13) | The marker is per file and the router refuses to mount a route without a handler (same split as `issue-views-display.yaml`, api #180). The six operations now have handlers in `internal/releases`. The merge module name of the moved operations is `planning-versions`; `x-module: releases` is set so the generated routes keep module `releases` |
| `planning-cycles-releases.yaml` refers to the moved `PlanningVersionScopeType` (`getPipelineUsage`) and `planning-versions.yaml` to `PlanningJobRef` through file references | Components stay one global namespace |
| `x-idempotent: true` became `claim-only` on `createVersion` and `updateVersion`; an `example` was added to the `{id}` path parameters and to the create and patch bodies | `claim-only`: the key prevents a second write, replaying the body needs the `IdemStoreBody` wiring in boot (platform, not this unit), as for `putViewMeDisplay`. The examples feed the conformance run (`internal/releases/handler_conformance_test.go`) |

Reading of `updateVersion` (owner decision A3 lists both atoms, mode `all`): the handler asks `version.manage` for name, description, dates and order and `release.manage` for `state` and `move_unresolved_to`, both when the body has both kinds. OPEN (owner): `filter` on `listVersionIssues` (filter AST) and `move_unresolved_to` on `updateVersion` answer 400 until the filter parser (F07) and F11-13 land; `hidden_count` is not returned.

## Cycle CRUD operations split into planning-cycles.yaml (F11-02, 2026-12-15)

| Change | Why |
|---|---|
| `getCycle`, `deleteCycle` and the schemas `CycleState`, `CycleCapacityUnit`, `Cycle` moved to the new `planning-cycles.yaml` (no `x-draqen-stability: designed`, `x-module: cycles`) | The designed marker is per file and the routes generator emits no route for a designed file; the five operations now have handlers (`internal/cycles`). Same split as `planning-versions.yaml` (F11-11) and `issue-views-display.yaml` |
| `planning-cycles-releases.yaml` refers to the moved `Cycle` and `CycleCapacityUnit` through file references; `planning-cycles.yaml` refers to `CycleCompletionSummary` (still designed, in the old file) | Components stay one global namespace |
| `x-idempotent: true` became `claim-only` on `createCycle` and `updateCycle`; an `example` was added to the `team_id` query parameter, the `{id}` path parameters and the create and patch bodies | `claim-only`: the key prevents a second write, replaying the body needs the `IdemStoreBody` wiring in boot (platform, not this unit), as for `putViewMeDisplay` and `createVersion`. The examples feed the conformance run (`internal/cycles/handler_conformance_test.go`) |

OPEN (owner): the 400 of `createCycle` for dates that break RULE-2 is `validation_failed` with the field path (`ends_at` or `cooldown_ends_at`); the `PATCH` of a started cycle's `starts_at` is `validation_failed` with the code `started_start_locked` and a date edit of a cooldown or completed cycle `not_editable`; both are 400, not 409, because the contract names 409 only for `Conflict` (stale `expected_version`, with the stored row). `listCycles` needs a cursor key: without `Module.CursorKey` it answers 503 (see the PR).

Review fix (F11-02, PR 215): `listCycles` and `CyclePage` went back to `planning-cycles-releases.yaml` (designed, unmounted). listCycles mounts when the lane A server key lands (a stable secret-store-backed cursor signing key for `Module.CursorKey`); `ListCycles`, the service `List` and the sealed cursor stay in `internal/cycles`, tested with a test key. The cycle settings are settings keys (data-model 03, rows `cycles.enabled`, `cycles.cooldown_days`, `regional.timezone`); a missing registry row now answers `503 cycles_policy_unavailable`, not an unknown-key error.

Delta fix (F11-02, PR 215): `createCycle` and `updateCycle` (with `CycleResult`, `CycleCreate`, `CyclePatch`) went back to `planning-cycles-releases.yaml` (designed). createCycle and updateCycle mount when lane A registers `cycles.enabled`, `cycles.cooldown_days` and `regional.timezone`; listCycles mounts when the stable cursor key lands. `getCycle` and `deleteCycle` do not read the policy and stay mounted. The service (Create, Update, List with the sealed cursor, the policy reader with its 503) and the handlers stay implemented and tested.

Remount (F11-02, PR 215): the registry rows `cycles.enabled`, `cycles.cooldown_days` and `regional.timezone` landed on main (settings rows and boot wiring), so `createCycle` and `updateCycle` (with `CycleResult`, `CycleCreate`, `CyclePatch`) are mounted again in `planning-cycles.yaml`. `listCycles` and `CyclePage` stay in `planning-cycles-releases.yaml` (designed): listCycles mounts when the stable cursor key lands. `regional.timezone` is registered at team scope only (default UTC): a team without its own value takes `workspace_regional.timezone`.

Mount of listCycles (F11-02, PR 215): the server key facility landed (F00-cursor-key: `App.DeriveKey(purpose)`, key from `CURSOR_KEY_REF`), so `listCycles` and `CyclePage` moved to `planning-cycles.yaml` and `Module.Register` fills the cursor key from `app.DeriveKey("cycles")` when `Module.CursorKey` is empty. Without the deployment key the list answers 503 (fail closed). The F11-01 sealed cursor (workspace, team, order binding) is kept and fed the derived key.

Mount of previewCycleCompletion (F11-03): the read-only preview needs nothing from the issues module, so `previewCycleCompletion` moved to `planning-cycles.yaml` (module cycles) and `Module.Register` binds it; it references `CycleCompletionPreview` in this file. `first` is 1..250, default 100, capped by `cycles.list_page_cap` like listCycles. `completeCycle` and `undoCycleCompletion` stay here, designed: completing moves issues and the issues module has no `BatchSetCycle` yet (the handler `CompleteCycle` exists and is tested with a fake mover, unmounted).


Mount of getCycleCapacity and putCycleCapacity (F11-09): both moved from `planning-cycles-releases.yaml` to `planning-cycles.yaml` (module cycles) and `Module.Register` binds them; they reference `CycleCapacity*` in this file. `putCycleCapacity` is `x-idempotent: true` and is mounted with its stored-body replay (`Module.IdempotencyRoutes`, `IdemStoreBody`; the replay `Authorize` checks the team is visible and asks `cycle.capacity.edit` with the own_only attributes of the rows of the body, hide flag false). The setting `cycles.capacity_enabled` (bool, workspace and team, default false, data-model 03 3.29) is registered by this unit in `internal/cycles/registry/settings.yaml`; while it is false a put answers 409 `capacity_disabled`. Both operations got a path `example` for the conformance run.
