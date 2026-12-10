# Paste log: `identity.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `identity.yaml` | F02 section 4.3 | 2026-12-10 | the F02-01 squash commit (draqen-docs source `main`, section 4.3 YAML block of 1,356 lines, 88 operations) | not run (F28-U39) | not run (F28-U37) |

## identity.yaml (F02-01, 2026-12-10)

Source: `features/F02-members-roles-access.md` section 4.3. The paste is not verbatim. Adaptations:

| Change | Why |
|---|---|
| The per-operation `x-draqen: {permission, entitlement, rate_cost, idempotent, expected_version}` map became `x-permissions`, `x-entitlement`, `x-cost`, `x-idempotent` | Canonical names (B48-1, F00-U74); the legacy map is rejected by the routes generator. |
| Operations whose `permission` list holds several atoms (the doc says "ANY of") keep the first atom as `x-permissions` and the rest as a YAML comment `# also (ANY of): ...`. 26 operations, listed in `tools/gen/routes/catalogue_firstatom_identity_test.go` | Same convention as `issues.yaml`; the handlers check the others. OPEN (owner): the doc means alternatives, so the first-atom form understates who may call the operation (for example `listInvitations` also admits `customer.org.member.manage`); the list form used by `webhooks-apikeys-oauth.yaml` would be exact. The convention is undecided. |
| `rate_cost: N` became `x-cost: { base: N }`; `per_object` became `{ base: 0, per_item: 1, item_param: first }` (section 4.2: 1 per object returned); `20+0.2_per_row` became `{ base: 20, per_item: 0.2, item_param: rows }`; `5_per_invitation` became `{ base: 0, per_item: 5, item_param: emails }` | Canonical `x-cost` object. OPEN: `per_object` base 0 here, base 1 in `issues.yaml` for `first`. |
| `expected_version: true` dropped | Not a canonical extension; the body schemas already carry `expected_version` (`ETag` and `If-Match` are the transport, 12-api-conventions). The doc marks `updateRoleAssignment`, `updateIssueShare` and `updateCustomerMember` with the flag but their body schemas lacked the field: added in the follow-up below. |
| `ip_limit: "30/min"` of `previewInvitation` dropped | No canonical extension; the limit is stated in the description and belongs to the F01 limiter configuration. OPEN. |
| `x-entitlement: "guest_access\|customers by member_type"` (`createInvitations`) and `"guest_access\|customers"` (`createIssueShare`) became `x-entitlement: null` with the text in a comment | The generator accepts one key; the choice depends on `member_type` in the body. OPEN: the handler checks it. |
| Public `previewInvitation` is `x-permissions: [none]` with `security: []`; `acceptInvitation` and `getMyPermissions` (empty list in the doc) are `[authenticated]` | Reuse of the merged fragments (`[none]` in `webhooks-apikeys-oauth.yaml`, `[authenticated]` in `developer-platform.yaml`). OPEN (owner): the convention for public and authenticated operations. `acceptInvitation` is called with a realm token by a person who is not yet a member; whether it is `bearer` is not decided. |
| Paths lost the `/v1` prefix; `servers` is `[{ url: /v1 }]`; tags are a block list | Same as the other fragments (`_base.yaml`). |
| Local `First` and `After` parameters, `Problem` and `PageInfo` schemas and the local `Problem` response removed; refs go to `common.yaml`. Every `default: Problem` became explicit status refs: `401` and `403` (not on the public operation), `404` (path parameters), `402` (`x-entitlement` set), `409` (writes), `422`, `429` | `common.yaml` owns the shared components, the merge rejects a redefinition, and the F28-U02 lint needs error refs per operation. OPEN: the 4.1 table gives `member_type_ceiling` and others 422 and `invitation_invalid` 410/404; `Gone` is not referenced yet. |
| `IdempotencyKey` header parameter added to every idempotent operation | Referenced from `common.yaml` as in `issues.yaml`. |
| `ViewAsSession` lost `token`; new `ViewAsSessionCreated` (`allOf` plus a read-only `token`) is the 201 response of `startViewAs`, which is `x-reveal-once: true` and `x-idempotent: claim-only` | Hygiene of PR #136: a one-time secret lives only in a separate `*Created` schema. The list and end operations return `ViewAsSession`. |
| `avatar_url` and the export link `url` got `format: uri`, `pattern: "^https://"`, `maxLength: 2000`; `status_url` got `maxLength: 2000` | Hygiene of PR #136 (https on URL fields). `status_url` is a relative URL in the docs of `JobRef` and has no https pattern. |
| Root `x-draqen-stability: designed` | No handler exists yet: the routes generator validates the fragment and emits no route, so `internal/gen` is unchanged (`make gen-platform` run, no diff). Remove the marker in the unit that builds the handlers. |

Not done (OPEN):
- The row also lists `internal/identity/http/routes.go` and `testdata/identity/mocks/*.json` (mock handlers). No mock server and no stub generator exist (see `PASTE-LOG/issues.md`), so the mock part follows the F00 contract tooling. `contract/examples/identity` is not created.
- Section 4.4 (cross-company grants API, `contract/org_grants.yaml`) is a separate fragment owned by D-F10-3 and is not part of this paste.
- Spectral and `redocly lint` were not run locally (CI has them).

Checked: canonical extension names only (`x-permissions`, `x-cost`, `x-entitlement`, `x-idempotent`, `x-reveal-once`); no `x-internal`, YAML merge keys, aliases, `$dynamicRef`, `$anchor`, `externalValue` or `externalDocs`; every permission atom and entitlement key exists in the catalogue (`tools/gen/routes` test and `contract/identity_ops_test.go`); no request or response schema exposes a secret outside a read-only `*Created` schema.

Source defects fixed in the paste: `Group.description`, `Role.description` and `AccessReview.summary` were quoted strings holding flow text (`"{ type: ... }"`) and did not parse as schemas; they are now real schemas (`description` gets `maxLength: 2000`).

## Follow-ups of the F02-01 review (2026-12-10)

| Change | Why |
|---|---|
| `startViewAs` references the `IdempotencyKey` parameter | The doc gives no `idempotent` flag for it, but the section 4.1 convention is `Idempotency-Key` on POST (the routes generator defaults POST to idempotent). Without the header the `x-idempotent: claim-only` marker could not be used and a retry would mint a second read-only session. The marker stays (the token is returned once, a replay records the status only). |
| `expected_version: { type: integer }` added to the body of `updateRoleAssignment`, `updateIssueShare`, `updateCustomerMember` | The doc marks these three with `expected_version: true` (and RULE-64 names the member PATCH), the pasted schemas had no such field. Same shape and optionality as `MemberPatch`; a mismatch is the existing `409` (`conflict` with the current object). |

OPEN (owner): `expected_version` is optional in these bodies, as in `MemberPatch`; the doc does not say whether a missing value is refused (428 or 422) or skips the check. `If-Match` as an alternative transport for these three is not specified either. The first-atom-only `x-permissions` convention is unchanged.
