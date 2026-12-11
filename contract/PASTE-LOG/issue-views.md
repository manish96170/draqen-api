# Paste log: `issue-views.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `issue-views.yaml` | F08 section 4 | 2026-12-10 | the F08-U01 squash commit (draqen-docs source `main` of 2026-12-10) | not run (F28-U39) | not run (F28-U37) |

## issue-views.yaml (F08-U01, 2026-12-10)

Source: `features/F08-list-board-layouts.md` section 4 (the YAML block of about 520 lines). The paste is not verbatim: 9 of the 11 documented operations are kept. Adaptations:

| Change | Why |
|---|---|
| `POST /issues/batch-update` (`batchUpdateIssues`) and `POST /issues/undo` (`undoIssueChange`) and their schemas (`BatchRequest`, `BatchResponse`, `BatchItemResult`, `UndoResponse`) not pasted | `issues.yaml` (F04-U01) already owns `/issues/batch-update` with `batchUpdateIssues` (same path and operationId, merge fails with `E_PATH_CONFLICT`) and `undoChange` on `/undo`. The two bodies differ (F08: `op`, `add_label_ids`, `move`, `atomic`; F04: its own `BatchRequest`). OPEN (owner): which body wins for bulk update and undo, and whether F08 keeps `POST /issues/undo`. |
| `x-rate-limit-cost` became `x-cost`: `1` is `{ base: 1 }`; `1 + nodes returned` is `{ base: 1, per_item: 1, item_param: first_per_group }`; `nodes returned` is `{ base: 0, per_item: 1, item_param: first }`; `1 + items` is `{ base: 1, per_item: 1, item_param: items }`; `ids` is `{ base: 0, per_item: 1, item_param: ids }`; `25` is `{ base: 25 }` | Canonical `x-cost` object. OPEN: `first_per_group` is a per-group cap, so the query cost is an upper bound, not the nodes actually returned. |
| `x-entitlement: null` added to the three `me-display` operations (the block omitted the key) | F00-U74: every operation carries the key or null. |
| `x-permissions` keeps the first atom; the rest is a YAML comment on `reorderIssues` (`issue.transition`, per-field `field.<key>.edit`) and on `putViewMeDisplay` and `deleteViewMeDisplay` (`me.prefs.edit`) | Same convention as `issues.yaml` and `identity.yaml`. Deferred conditional atoms: CLOSED for the three display operations by owner decision A3 (2026-12-11, stricter reading, see below); `reorderIssues` is still designed and keeps its comment. |
| `tags: [issue-views]` on every operation; `x-draqen-stability: designed`; `x-idempotent: true` on `reorderIssues` and `putViewMeDisplay` (both take `Idempotency-Key`) | The merge requires tags; designed marks that no handler exists, so the routes generator emits no routes (`internal/gen` unchanged). Remove the marker in the unit that builds the handlers. |
| Local `IdempotencyKey` parameter and local `Problem` response removed; refs go to `common.yaml` parameters and the shared `ValidationFailed`, `EntitlementRequired`, `Forbidden`, `NotFound`, `Conflict`, `RateLimited` responses (`reorderIssues` 422 is `GateFailed`; insights 422 is `ValidationFailed`, 504 stays inline with `common.yaml` `Problem`) | Shared responses carry the headers; `common.yaml` owns the shared ones. |
| Dropped the fragment `security` and `securitySchemes` | `_base.yaml` declares `bearerAuth`. |
| `common.yaml#/components/schemas/FilterAst` was replaced by a local `IssueViewFilter` (object, bounded to 64 properties) | `common.yaml` had no `FilterAst`, so the reference dangled. DONE with F07-U01 (2026-12-11): the local component is removed and `ViewSpec.filter` references `common.yaml#/components/schemas/FilterAst` again, as the source block did. |
| `Group` renamed `IssueViewGroup`, `Count` renamed `IssueViewCount` | `Group` already exists in `identity.yaml` (F02) and `Count` is a name F04 documents; the merge rejects component clashes. |
| `InsightsResult` defined as a schema from the comment of the source block | The block referenced it but only described it in a comment; the merge needs the definition. Marked after the first release (batch 33 proposal). |
| Bounds added: `maxLength` on every free string (keys, field names, cursors, `tz`, `segment`), `maxItems` on arrays, `maxProperties` on filter, counts (20), `expected_versions`, `wip_limits`, `by_segment`; `minimum: 0` on counts and `version` | #136 hygiene rules (bounded query and filter DSL fields). |

Not done here: the F08 row also lists `draqen-ui/mocks/issue-views/handlers.ts` (UI repo, not this PR) and Go and TS stubs (no stub generator exists, see `PASTE-LOG/issues.md`). `redocly lint` was not run locally.

## x-permissions-mode sweep (2026-12-11)

Source: F08 section 4 endpoint summary and section 6; no operation moved to a mode in this sweep.

- OPEN, left as first atom plus comment (conditional atoms): `reorderIssues` (`issue.transition` only when the patch has `status_id`, `field.<key>.edit` per patched field), `putViewMeDisplay` and `deleteViewMeDisplay` (`me.prefs.edit`). They stay in the `firstAtomOnly` list of `catalogue_check_test.go`.
- OPEN, doc and fragment differ: the F08 table lists `view.read` + `me.prefs.edit` for `GET/PUT/DELETE /v1/views/{id}/me-display`, but `getViewMeDisplay` carries only `view.read` and the table does not say whether `+` means all. Section 6 says "Own display override: `me.prefs.edit`". Owner to decide.
- OPEN, doc names conditional atoms the fragment does not carry: `getTeamIssueTabs` (`issue.triage` for the Triage tab, `servicedesk.read` for the Queue tab).
- The F08 table does not state any ANY-of rule for these fragments.

Owner decision A3 (2026-12-11, the stricter reading of atoms): CLOSED for `reorderIssues` and `getTeamIssueTabs`, replaces their OPEN notes. `reorderIssues` lists `[issue.update, issue.transition, "field.<key>.edit"]` (the dynamic family literal, as `triageAccept` does), `getTeamIssueTabs` lists `[issue.read, issue.triage, servicedesk.read]`, both `x-permissions-mode: all`; the F08 table says "+" and the doc has no ANY-of statement. Known over-restriction, to revisit when the authorisation wiring reads the mode: the handler narrows by `status_id` in the patch, by the patched fields and by the tabs shown. `reorderIssues` left the `firstAtomOnly` list. NOT changed here: `getViewMeDisplay`, `putViewMeDisplay`, `deleteViewMeDisplay` (they move to `issue-views-display.yaml` in PR #180, which sweeps them; their `firstAtomOnly` names stay).

## F08-U22 (2026-12-11): per-user display override split into its own fragment

| Change | Why |
|---|---|
| `getViewMeDisplay`, `putViewMeDisplay`, `deleteViewMeDisplay` and the schemas `DisplayOptions` and `ViewUserState` moved to `issue-views-display.yaml` (no `x-draqen-stability: designed` marker); `issue-views.yaml` keeps the other six operations, still designed | The marker is per file and the router refuses to mount a route without a handler. The three operations now have handlers in `internal/issueviews`. The merge module name of the moved operations is `issue-views-display`; `x-module: issue-views` is set so the generated routes keep module `issue-views`. |
| `x-auth: bearer` and `x-module` added; `401`, `403`, `429` added to the three operations; `x-permissions` of GET, PUT and DELETE is `[view.read, me.prefs.edit]` with `x-permissions-mode: all` (GET changed on 2026-12-11, owner decision A3: the F08 table lists both atoms for GET; the handler now also requires `me.prefs.edit` on GET, a denial is 403) | The routes generator needs them; the owner convention on multi-atom operations is now decided in `contract/README.md`. |
| `ViewUserState.version` and `expected_version` minimum is 0 (was 1) | An override that is not stored reports version 0. `expected_version` 0 means "create only when none exists", so two first writers cannot both win. |
| PUT is `x-idempotent: claim-only` (was `true`) | Full response replay needs an `IdemStoreBody` route entry with an `Authorize` callback in the boot wiring, which no operation has yet. OPEN (platform owner). |

Owner decision A3 (2026-12-11): stricter reading of atoms. `getViewMeDisplay` now lists `[view.read, me.prefs.edit]` like the other two display operations, all three with explicit `x-permissions-mode: all` (F08 sections 4 and 6 list no ANY-of). No `catalogue_firstatom_*` registry covered these operations, so none was removed.
OPEN (non-blocking, waived by owner): mock-server coverage, tracked in F26-U29 (draqen-ui).
Merge note (#180 after #175): `putViewMeDisplay` and `deleteViewMeDisplay` left the `firstAtomOnly` list here, since both list `[view.read, me.prefs.edit]` with mode `all`; the sweep note above that keeps their names is superseded.
