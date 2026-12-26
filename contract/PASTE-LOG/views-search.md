# Paste log: `views-search.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `views-search.yaml` | F07 section 4a | 2026-12-11 | the F07-U01 squash commit (draqen-docs source `main` of 2026-12-10, YAML block of about 650 lines, 36 operations, 36 schemas) | not run (F28-U39) | not run (F28-U37) |

## views-search.yaml (F07-U01, 2026-12-11)

Source: `features/F07-filters-search-views.md` section 4a (the sections 6 and 8.8 permission and visibility rules and the row F07-U01 of section 10 were read for the notes below). The paste is not verbatim. The YAML was regenerated from the source block, not edited by hand. Adaptations:

| Change | Why |
|---|---|
| `FilterAst` is no longer a local schema: it is added to `common.yaml` (`type: object`, `maxProperties: 64`, `and` and `or` arrays of at most 50 `FilterAst`, `additionalProperties: true`) and every fragment `$ref`s `common.yaml#/components/schemas/FilterAst`. `issue-views.yaml` dropped its `IssueViewFilter` placeholder for the same reference (see `PASTE-LOG/issue-views.md`) | One shared type; the comparator shapes stay in `contract/schemas/filter-ast.v1.json` and in `Validate` (registry driven). |
| `x-permission`-less source: the atoms were prose in `summary` and `description`. Each operation now has `x-permissions` (see the atom table below), `x-entitlement` (`core`; `share_links` on the 3 share-link operations), `x-cost`, `x-audit` where section 6.1 names an audit level, `tags` (`filters`, `search`, `views`, `recents`) and root `x-draqen-stability: designed` | Canonical extensions (B48-1, F00-U74). No handler exists, so the routes generator validates the fragment and emits no route. Remove the marker in the unit that builds the handlers (F07-U11, U13, U30). |
| Multi-atom operations list every atom they can need with `x-permissions-mode: all` (owner decision A3, 2026-12-11, the stricter reading; `any` only where the doc says ANY-of, and this section has none). Twelve operations, see the atom table. No operation uses the comment form, so nothing is in a `catalogue_firstatom_*_test.go` list | The conditional atoms (by scope, request type, body value or field) are not ANY and not unconditional ALL; per A3 they are `all`. The handler still narrows by request (own sidebar pin needs `me.layout.edit`, a team tab `view.pin`, and so on), so the contract list over-restricts the common path once the runtime reads the mode. Same wording as `sla.md` and `docs.md`. |
| `x-cost`: `GET /search` = 20 + 0.1 per row is `{ base: 20, per_item: 0.1, item_param: first }`; command menu 5 is `{ base: 5 }`; `/filters/parse` and `/filters/validate` 2 is `{ base: 2 }`; view CRUD 1 is `{ base: 1 }`; `runView` "cost of the underlying list (`first` + 5)" is `{ base: 5, per_item: 1, item_param: first }`; `exportViewCsv` is `{ base: 25 }` (not in the doc: proposal); the paged lists carry `per_item: 0.1` on `first` (proposal, the doc gives no figure); `listRecentItems`, `touchRecentItems` and `suggestFilterValues` likewise | Canonical object. OPEN (owner): the numbers marked proposal. |
| `[authenticated]` (with `x-auth: bearer`) on `getFilterRegistry`, `parseQuery` and `validateFilter` | The doc says "no atom beyond authentication"; lane A convention. |
| Local `Problem` response and schema, `securitySchemes`, the local `IdempotencyKey` parameter, `PageInfo` (the source `PageInfo` had `has_previous_page` required and no `total_count`) removed; shared responses used: `Unauthorized`, `Forbidden`, `NotFound`, `ValidationFailed` (400 and 422), `EntitlementRequired` (402), `Conflict`, `RateLimited`. 401, 403 and 429 on every operation; 404 on every `{id}` path; 400 on bodies and queries; 409 and 422 on the writes; 402 where an entitlement applies | Explicit references per operation (F28-U02 lint). `page_info` now follows the forward-only common `PageInfo` (the source asked for a backward cursor on view lists; no `before` parameter exists in the source operations either). |
| Paths lose the `/v1` prefix (`servers: /v1`); `security` of the fragment dropped | `_base.yaml` declares `bearerAuth`. |
| `Display` renamed `ViewDisplay` | Schemas are one global namespace; `Display` is too generic and `PASTE-LOG/issue-views.md` has its own display types. No other clash was found: the merge ran without `E_COMPONENT_CLASH`, `E_PATH_CONFLICT` or `E_OPERATION_ID_DUPLICATE`. |
| `parseQuery`, `validateFilter` and `runView` are `x-idempotent: false` and take no `Idempotency-Key`; every other POST and PATCH takes the shared `IdempotencyKey`. Pin and subscribe are PUT upserts (idempotent by nature). `setViewShares` is a PUT without the header | They are read-only POSTs. The source honours the key only on `createView`, `createViewShareLink` and `restoreViewVersion`; the routes generator defaults POST and PATCH to idempotent, so the other writes carry the header too (as `docs.yaml`). `updateView` keeps `expected_version` in the body. OPEN: the `If-Match` header of the source prose is not modelled. |
| `ShareLinkCreated.token` and `.url` are `readOnly` and bounded (the token is shown once); `ShareLink` carries only `token_prefix`. `createViewShareLink` and `revokeViewShareLink` have `x-audit: security`, `setViewShares` `security`, the others of section 6.1 `log` | Section 6.1 audit column. OPEN (owner): `x-reveal-once` and `x-idempotent: claim-only` are not set on `createViewShareLink`; same open question as `docs.md`. |
| Bounds added (PR #136 hygiene): `maxLength` on every free string (names 120, text 8192, urls 2048, filter query parameter 131072 for a 64 KB AST url-encoded), `maxItems` on every array, `maxProperties` on every open object (`ViewDisplay` 64, registry fields 32), `minimum: 0` on counts, `minimum: 1` on versions; `first` has `minimum: 1` | `contract/views_search_hygiene_test.go` fails on an unbounded string or array reachable from a request. |
| Source defects fixed: `description: '{ type: [string, ''null''] }'` on `View.description`, `ViewCreate.description` and `ViewPatch.description` (a flow scalar quoted by mistake) is now a nullable string; `409`, `200` and `202` responses given as bare descriptions (`view.name_taken`, `text/csv stream`) keep the text as the response description; `Cursor` (unused) not pasted | The source would not have loaded as a schema. |
| `exportViewCsv` 200 has no body schema (`text/csv`); the 202 is the F21 export job without a body schema | The source gives none. OPEN (owner): the 202 body (job id) once F21 defines it. |
| `QueryRequest` pasted but unused by this fragment | The source describes it as the shared body of `POST /issues/query`, `/projects/query` and `/customers/query`, which other modules own. Its `before` and `last` fields stay as in the source although `common.yaml` has no backward paging. OPEN (owner): drop them or add backward paging. |

### Permission atoms and entitlements per operation

All multi-atom rows use `x-permissions-mode: all` (owner decision A3, 2026-12-11).

| Operation(s) | `x-permissions` | Notes kept in the description (why the atoms are listed) |
|---|---|---|
| `getFilterRegistry`, `parseQuery`, `validateFilter` | `[authenticated]` | |
| `suggestFilterValues` | `member.read`, `label.read`, `team.read`, `project.read` | the atom depends on the requested field |
| `search` | `search.use`, `issue.read`, `project.read`, `doc.read`, `customer.read`, `member.read`, `view.read`, `search.attachments`, `search.semantic` | per-type read atoms; `search.attachments` with entitlement `search_attachments` for `scope=attachments`; `search.semantic` with entitlement `ai` for `mode=semantic` |
| `commandMenuSearch` | `search.use`, `issue.read`, `project.read`, `member.read`, `team.read`, `label.read`, `doc.read`, `view.read`, `customer.read` | per-provider read atom (section 8.9) |
| `listRecentSearches`, `recordRecentSearch`, `clearRecentSearches`, `listRecentItems`, `touchRecentItems` | `me.favorites.manage` | |
| `reindexSearch` | `search.reindex` | audit log |
| `listViews`, `getView`, `listViewVersions` | `view.read` | |
| `runView` | `view.read`, `issue.read`, `project.read`, `customer.read` | the entity read atom depends on the view entity |
| `createView` | `view.create`, `view.create.shared` | the second for team and workspace scope |
| `updateView` | `view.edit`, `view.create.shared` | the second for a scope change |
| `setViewOwner` | `view.edit`, `view.create.shared` | the second unless the caller is the current owner |
| `deleteView`, `restoreView` | `view.delete` | |
| `restoreViewVersion` | `view.version.restore` | |
| `listViewShares` | `view.share` | |
| `setViewShares` | `view.share`, `view.share.customer` | the second for customer grants, with entitlement `service_desk` |
| `listViewShareLinks`, `revokeViewShareLink` | `view.share_link.manage` | entitlement `share_links` |
| `createViewShareLink` | `view.share_link.manage`, `view.public_snapshot` | the second for mode `public_snapshot`, with entitlement `public_snapshot` |
| subscription operations, `listMyViewSubscriptions` | `view.subscribe` | |
| `duplicateView` | `view.create`, `view.create.shared` | the second for a shared copy |
| `moveView` | `view.create.shared` | |
| `exportViewCsv` | `export.view` | |
| `pinView`, `unpinView` | `view.pin`, `me.layout.edit` | `me.layout.edit` for an own sidebar pin |

Sweep 2026-12-11 (owner decision A3, stricter reading of atoms): CLOSED, replaces the earlier OPEN note on the deferred conditional atoms. `suggestFilterValues`, `duplicateView`, `pinView` and `unpinView` moved from `any` to `all` (their atom depends on a field or the target scope, the doc has no ANY-of statement). `contract/views_search_hygiene_test.go` pins the atom count and `all` for the twelve operations. Known over-restriction, to revisit when the authorisation wiring reads the mode: a caller holding only the unconditional atom cannot pass the static list. Runtime enforcement of `x-permissions-mode` is a lane A follow-up.

### Other files of the row

- `contract/schemas/filter-ast.v1.json`: the schema of data-model 04 section 9.7, with two changes. The `anyOf` replaces `oneOf` on the field comparators: with `oneOf` every comparator on ids and strings (`{"eq":"me"}` matches `idCmp`, `strCmp` and `dateCmp`) fails the schema, including the example of 9.7. `maxItems: 200` is added to the `in` and `nin` arrays of `strCmp`, `numCmp` and `dateCmp` (section 4.1 limit). OPEN (owner): correct data-model 04 9.7 and `04` in the docs repo the same way. `contract/filter_ast_schema_test.go` validates the 9.7 example and rejects an unknown comparator and a non-array `and`.
- `contract/conformance/query/tokens.json` and `registry.fixture.json`: skeletons (the token set of the EBNF in 8.4.1 and a 7 field frozen registry in the entry shape of 4.6). F07-U02, U08 and U09 extend or replace them; no case files (`*.jsonl`, `datasets/`) are added (F07-U10).

Not done (OPEN):
- OPEN (non-blocking, waived by owner, 2026-12-11): mock-server coverage ("mock server serves every path" of the row F07-U01). The mock lives in draqen-ui and is tracked in F26-U29; no `mock/` fixtures and no `contract/examples/views-search` here.
- No Go or TS stubs (no stub generator exists, see `PASTE-LOG/issues.md`).
- The 36 operations: the doc's list is complete, no operation was omitted. No path or operationId clashes with another fragment (`/views/{id}/me-display` of `issue-views.yaml` is a different path; the F08 `/search`-like routes do not exist).
- Section 4a describes `GET /v1/search` filter semantics (`filter` query is url-encoded JSON); the shared query parameter `Filter` of `common.yaml` is not used because `search` caps it at 131072 characters here.
- `redocly lint` was not run (not in the repo tooling); Spectral on the merged file reported 0 errors.

## F07-U02 (2026-12-13): getFilterRegistry split into its own fragment

| Change | Why |
|---|---|
| `getFilterRegistry` and the schemas `EntityType` and `FilterRegistry` moved to `views-search-registry.yaml` (no `x-draqen-stability: designed` marker); `views-search.yaml` keeps the other 35 operations, still designed and now referencing `views-search-registry.yaml#/components/schemas/EntityType` | The marker is per file and the router refuses to mount a route without a handler. Same pattern as `issue-views-display.yaml`. `x-module: filters` keeps the generated route in module `filters`; the merge module name is `views-search-registry`. |
| `400` added to the operation | An unknown `entity_type` is `validation_failed`. |

## F07-U11 split (parseQuery, validateFilter)

`parseQuery` and `validateFilter` moved to `contract/views-search-filters.yaml` (module `filters`, no designed marker) with the schemas `Diag`, `ParseRequest`, `ParseResponse`, `ValidateRequest` and `ValidateResponse`; `views-search.yaml` references `Diag` there. They now carry `x-module: filters` and `x-body-limit: 128KiB` (the 8192 byte text bound and the 64 KiB AST bound, plus envelope). `suggestFilterValues` stays designed in `views-search.yaml`: no value source has a visibility-safe production reader yet. Example requests live in `contract/examples/views-search-filters/`.
