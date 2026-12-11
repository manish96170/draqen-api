# Paste log: `webhooks-apikeys-oauth.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `webhooks-apikeys-oauth.yaml` | F19 section 4.2 | 2026-12-09 | the F19-01 squash commit (draqen-docs source `main`, section 4.2 YAML block of 761 lines) | not run (F28-U39) | not run (F28-U37) |

## webhooks-apikeys-oauth.yaml (F19-01, 2026-12-09)

Source: `features/F19-webhooks-api-keys-oauth.md` section 4.2. The paste is not verbatim. Adaptations:

| Change | Why |
|---|---|
| `x-permission: a \| b` became `x-permissions: [a, b]`, one list per operation; the prose (own versus all, conditions) moved into the operation `description` | B48-1, F00-U74: the singular alias is rejected. The list is documentation plus lint (the handler enforces); the alternatives are not an AND. |
| `x-rate-cost: "first*N"` became `x-cost: { base: 0, per_item: N, item_param: first }`; `x-rate-cost: 10` became `x-cost: { base: 10 }`; operations without a cost got the section 4.1 default (`base: 1` for a read, `base: 5` for a write) | B48-1. The default is stated in 4.1 but was not written on each operation. |
| `receiveIncomingWebhook`: `x-rate-cost: none (own limiter ...)` became `x-cost: { base: 0 }` | Own limiter `rate_limit_per_min`; the text is in the description. |
| `x-entitlement: null` added where the block had none | F00-U74: every operation carries the key or null. OPEN: 4.2 gates only `listWebhooks`, `createWebhook`, the key and OAuth lists and creates; whether the other webhook operations also need `webhooks` is not decided. |
| Public or credential-less operations (`receiveIncomingWebhook`, `oauthAuthorize`, `oauthToken`, `oauthRevoke`) got `x-permissions: [none]` and keep `security` | Same pseudo-atom as `developer-platform.yaml` (F28-U01). CLOSED (owner decision, Dec 10 2026): `[none]` for public, `[authenticated]` for any signed-in user. The seven multi-atom key operations and `decideAuthorizationRequest` list all atoms with `x-permissions-mode: any` (the feature text reads "own | broader", one branch suffices; `decideAuthorizationRequest` is `oauth.authorize` for a user actor or `oauth_app.manage` for an app actor). |
| `x-audit: log (personal) / security (workspace)` on `createApiKey` became `x-audit: security`, with the split in the description | The generator accepts only `log` or `security`. |
| Dropped `GET /v1/api/usage` (`getApiUsage`), `GET /v1/openapi.json` (`getOpenApi`) and the schema `ApiUsage` | `developer-platform.yaml` (F28-U01) already owns the same paths, `getApiUsage` and `ApiUsage` (a second operation would be a duplicate route and a schema collision). OPEN: F19 4.2 declares them as slice `c` and `a` with `x-cost: 20` and a `group_by` and `credential_id` query; the owners reconcile them in `developer-platform.yaml` (F28-U09, F19-15). Consequence: this fragment carries slices `a` and `b` only. |
| Shared references became `common.yaml#/components/...` (parameters `First`, `After`, `IdempotencyKey`; schemas `Problem`, `PageInfo`; the local `Problem` response became `Forbidden` (403), `EntitlementRequired` (402), `ValidationFailed` (400, 422), `NotFound`, `Conflict`, `Gone`, `RateLimited` by status) | Shared components live in `common.yaml`. The local `Problem`, `PageInfo`, `First`, `After` and the response `Problem` were removed. A 413 keeps an inline response (no shared one). |
| Security: the local `bearer` scheme and the root `security` were removed (`_base.yaml` declares `bearerAuth` as default); `endpointSecret` stays | One default scheme for the merged file. |
| `403` added to every `x-mints-secret` operation that lacked it, and `409` (`replay_unavailable`) to every `x-reveal-once` operation that lacked it | The acceptance row (`x-mints-secret` operations answer 403 in the spec) and 4.1 (reveal-once replay answers 409). |
| Servers stay `/v1` and paths stay relative; the unused tags `usage` and `spec` were removed; `info` is a one-line object with a description | Matches `_base.yaml` and the other fragments. |
| Root `x-draqen-stability: designed` | No handler exists for any of these operations: the routes generator validates the fragment and emits no route. Remove the marker in the unit that builds the handlers (F19-04 and following). |

Not done (OPEN):
- `internal/openapi/embed.go` and the mock server of the F19-01 row are not part of this paste. The directory does not exist, the examples folder `contract/examples` is empty, and the publication handler is F19-15 and the spec pipeline F28; the mock returns no examples yet.
- `/.well-known/oauth-authorization-server` is listed in 4.1 as unauthenticated but has no operation in 4.2 (to be added by the F19b OAuth unit or in `developer-platform.yaml`).
- `x-write-envelope: bare` is on every write; reads carry no envelope (as in `developer-platform.yaml`).
- Spectral was not run locally (CI has it).

Checked and unchanged: canonical extension names only (`x-permissions`, `x-cost`, `x-entitlement`, `x-slice`, `x-write-envelope`, `x-mints-secret`, `x-reveal-once`, `x-escalation-check`, `x-idempotent: claim-only`, `x-audit`); no `x-internal`, YAML merge keys, aliases, `$dynamicRef`, `$anchor`, `externalValue` or `externalDocs`; every permission atom exists in the catalogue.
