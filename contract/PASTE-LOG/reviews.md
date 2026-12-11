# Paste log: `reviews.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `reviews.yaml` | F29 section 4.3 | 2026-12-10 | the F29-U01 squash commit (draqen-docs source `main`, section 4.3 YAML block of 992 lines, 39 operations, 46 schemas of which the local Problem is dropped) | not run (F28-U39) | not run (F28-U37) |

## reviews.yaml (F29-U01, 2026-12-10)

Source: `features/F29-code-reviews.md` section 4.3. The paste is not verbatim. The file is re-emitted from the parsed block (flow style kept where short), so line numbers differ from the doc. Adaptations:

| Change | Why |
|---|---|
| Paths lose the `/v1` prefix; `servers: [{url: /v1}]`; tags carry a description | Same as the other fragments (`_base.yaml`). |
| `x-permission: a` became `x-permissions: [a]`. Two operations name several atoms and list all of them with an explicit mode (swept 2026-12-11, was first atom plus a `# also` comment; their `firstAtomOnly` list is gone): `submitReview` is `[review.comment, review.approve]` with `x-permissions-mode: any` (B58-PERM1 follow-up, was `all`), `listIssuePullRequests` is `[issue.git_link.read, review.read]` with `all` | Same convention as `issues.yaml` (README of `tools/gen/routes`). RESOLVED. Reading of `submitReview`: the doc picks the atom by `event` (a body value), neither ANY nor ALL; no atom is required on every call, so B58-PERM1 has nothing to list alone. `any` lets either holder reach the handler, which requires the atom matching the event (comment needs `review.comment`, approve and request_changes need `review.approve`); `all` would have locked out approvers without `review.comment`. Flagged to the owner in the PR. `listIssuePullRequests`: the doc says "needs both", so `all`. |
| `x-rate-cost: N` became `x-cost: {base: N}`; operations without it got `{base: 5}` when they are provider writes (the section 4.1 line "writes 5") and `{base: 1}` otherwise (reads, settings rows, preferences) | Canonical name. OPEN: section 4.1 gives no number for the personal and settings writes; 1 is a default, not a decision. |
| `x-source` (mirror, provider, settings) removed and moved into each operation `description` ("Data source: ...") | Not a canonical extension (the generator rejects unknown `x-*`). OPEN (lane A): whether `x-source` becomes canonical (the SDK, the mock server and the mode check in F29-U10 could read it). Nothing machine-readable carries it today. |
| `x-audit: review_diff.viewed (first view per user, PR and day)` on `getReviewFileDiff` became `x-audit: log`, the event name is in the description | The generator accepts `log` or `security`. The section 6.1 table also names `log` for the other writes and `security` for the code-access operations; those are not added (the block does not carry them). OPEN: add `x-audit` to `submitReview`, `mergeReview`, comment writes and `security` to `setRepoCodeAccess`, `purgeReviewCache`. |
| `x-ndjson` is not used by the source; the diff stream is the media type `application/x-ndjson` of `getReviewFileDiff` only | Nothing to adapt. |
| Local `Problem` response and schema removed; every `Problem` ref became explicit status refs to `common.yaml`: `401`, `402` (every operation has `x-entitlement`), `403`, `404` (path parameter), `409` (every write), `422`, `429`. `413` (`diff_too_large`) on `listReviewFiles` and `getReviewFileDiff` is an inline `application/problem+json` response | `common.yaml` owns the shared components; the F28-U02 lint needs the refs per operation. The review-specific codes (`review_mode_disabled`, `code_access_disabled`, `account_not_linked`, `account_needs_reauth`, `provider_forbidden`, `provider_unavailable` 502, `provider_rate_limited`, `diff_too_large`, `unsupported_by_provider`, `merge_blocked`, `head_moved`) are not an enum on `Problem.code` (open string); they live in `internal/reviews/api/errors.go` with their status. `502 provider_unavailable` and `429 provider_rate_limited` have no declared response beyond the shared `429`. OPEN: a 502 shared response does not exist. |
| Local `First`, `After`, `IdempotencyKey` removed; refs go to `common.yaml#/components/parameters/...`. `IdempotencyKey` was added to every `POST` and `PATCH` (the generator defaults them to idempotent) and to `setReviewReaction` (a `PUT`; section 4.1 names reactions) with `x-idempotent: true` | The doc requires `Idempotency-Key` on submit, merge, comment, reaction; the others follow the generator default. The shared parameter is `required: false`, the doc made it required. |
| Inline `page_info` objects became `$ref: common.yaml#/components/schemas/PageInfo` | Shared component; `PageInfo.end_cursor` is required there. |
| `MergeRequest` became `ReviewMergeRequest` and `MergeResult` became `ReviewMergeResult` | `MergeRequest` clashes with F14 and `MergeResult` exists in `identity.yaml` (E_COMPONENT_CLASH). The merge reports no other clash. |
| `nullable: true` became `type: [T, "null"]` (the 3.1 form; `Guide.error_code` enum already listed `null`) | OpenAPI 3.1 has no `nullable`. |
| Every `format: uri` field got `pattern: "^https://"` and `maxLength: 2000`; `Comment.body_markdown` and the suggestion replacement got `maxLength: 60000`; `ReviewPr.title` got `maxLength: 1000` | Hygiene of PR #136 (https on URL fields, bounded rich text). OPEN: `PrRef.url` for a self-hosted provider over http is refused by the pattern. |
| Source defect: `"204": {description: unlinked, token revoked at the provider best effort and wiped}` (unquoted comma, read as an extra key; Spectral reported `oas3-schema`) is now one quoted description | Same defect class as the F20 and F19 pastes. |
| `resyncReview` and `generateReviewGuide` gained a `description` | Spectral `operation-description`. The other warnings of that rule match the sibling fragments. |
| Root `x-draqen-stability: designed` | No handler exists yet: the routes generator validates the fragment and emits no route (`make gen-platform` run, no diff). Remove the marker in the unit that builds the handlers. |

Judgement calls:
- **Start day 1.** F29 depends on F20 (integrations), whose contract is merged (`integrations.yaml`, F20-U01). F29-U01 depends on no unit (`none`), so the contract is pasted now, ahead of the F20 handlers. The only cross-fragment reference is the shared `common.yaml`; the repo and integration ids are plain uuids, so no ref to `integrations.yaml` exists.
- **Secrets.** `authorizeReviewAccount` takes a PAT as `token` (`writeOnly: true`); no response schema carries a token (`ReviewAccount` is a status view). No `x-mints-secret` or `x-reveal-once` operation exists, so no `*Created` schema was needed.
- **Entitlements.** `reviews` for every operation except the two guide operations (`reviews_ai`). Both keys exist in the catalogue snapshot.

Checked: every `x-permissions` atom (`review.read`, `review.code.read`, `review.comment`, `review.approve`, `review.merge`, `review.manage`, `review.code_access.manage`, `review.preferences`, `issue.git_link.read`) and both entitlement keys exist in the catalogue snapshot (`tools/gen/routes` check and `contract/reviews_ops_test.go`); nothing was missing for lane A DECISIONS. Canonical extension names only (`x-permissions`, `x-entitlement`, `x-cost`, `x-audit`, `x-idempotent`, `x-draqen-stability`); no `x-internal`, YAML merge keys, aliases, tags, `$dynamicRef`, `$anchor`, `externalValue` or `externalDocs`; `x-rate-limit` not used.

Also added with the paste (F29-U01 files):
- `internal/reviews/api/types*.go`, `errors.go` (the row says `problems.go`; the smallfiles lint allows only `errors` and its allow-list must shrink, so the name follows the lint): request and response structs for every schema and every inline operation body (generated once from the contract, no DTO generator exists), the problem code constants with their status, merge blockers and conflict reasons. `types_test.go` keeps each struct equal to its schema (field names, and required equals no `omitempty`).
- `contract/reviews_ops_test.go` (39 operations, tags, extensions, atoms and entitlements, refs, idempotency parameter, writeOnly token), `tools/contract/merge/reviews_test.go`.
- CODEOWNERS lines for `/internal/reviews/`, `/db/migrations/reviews/` and `/contract/reviews.yaml`.

Not done (OPEN):
- The row's "examples validate": `contract/examples/reviews/` is not created (the block has no examples; the F20 paste wrote its own). To follow with the handler units.
- "spectral lint passes": run locally on the merged file (0 errors; `operation-description` warnings like the siblings).
- Section 4.2 (`GET /r/{provider}/{path...}` browser route) is outside `/v1` and not part of the OpenAPI block.
