# Paste log

Records when each fragment stops being a placeholder and becomes the only contract. Until a row exists for a fragment, section 4 of its owning feature doc is normative (`docs/12-api-conventions.md`, top note). The paste check (F28-U39) verifies the order below.

Order: foundation (`_base.yaml`, `common.yaml`), `developer-platform`, `webhooks-apikeys-oauth`, `issues`.

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `_base.yaml`, `common.yaml` | F00-U56 | not yet | | not run | not run |
| `developer-platform.yaml` | F28 section 4 | 2026-12-09 | the F28-U01 squash commit (draqen-docs source `62c4f8d1`) | not run (F28-U39) | not run (F28-U37) |
| `webhooks-apikeys-oauth.yaml` | F19 section 4.2 | not yet | | not run | not run |
| `issues.yaml` | F04 section 4.12 | not yet | | not run | not run |

## developer-platform.yaml (F28-U01, 2026-12-09)

Source: `features/F28-sdks-cli-mcp-explorer.md` section 4 (draqen-docs `62c4f8d1`), the YAML block of 453 lines. The paste is not verbatim. Adaptations:

| Change | Why |
|---|---|
| Dropped `GET /v1/version` (`getVersion`) and the schema `VersionInfo` | `platform.yaml` (F00-U04, built, served by `boot.PlatformRoutes`) owns `getVersion` and `Version`. Its route behaviour is unchanged. OPEN: F28 8.4 describes `min_sdk`, `build`, `released_at` and a `Cache-Control` header that the F00 `Version` schema lacks; the owners reconcile it (F28-U09), by extending `Version` in `platform.yaml`, not by a second operation. |
| Shared references became `common.yaml#/components/...` (responses `Unauthorized`, `Forbidden`, `Conflict`, `ValidationFailed`, `RateLimited`, `EntitlementRequired`; parameters `IdempotencyKey`, `First`, `After`; schema `PageInfo`) | The block used local `#/components/...` references to components that live in `common.yaml` (25 dangling references in the dry run). References to the fragment's own schemas stay local. |
| `EntitlementRequired` | Already defined in `common.yaml` (error envelope `Problem`, the shared headers). Nothing added there. |
| `x-entitlement: none` became `x-entitlement: null`; `x-entitlement: null` added where the block had none (`getCapabilities`, `mcpStreamNotSupported`, `getOAuthProtectedResourceMetadata`) | F00-U74: every operation carries the key or null; the same spelling as `platform.yaml`. |
| Removed `x-rate-limit` from `createExplorerToken` (the text moved into its description) | `x-rate-limit` is rejected by the routes generator until R2-O5 is verified (B48-1). |
| Fragment `servers: [{ url: / }]` and `servers` repeated on every path item; paths stay absolute (`/v1/...`, `/mcp`, `/.well-known/...`) | The merged file declares `/v1` once. Two paths are at the host root and `/v1/mcp` (settings) and `/mcp` (endpoint) would collide if the prefix were stripped. |
| Flow-mapping descriptions with a comma or a colon are quoted; `info` is a one-line object with a description | A comma in an unquoted flow value made YAML read an extra key (Spectral `oas3-schema` errors on `202`, `405` and `info`). |
| Root `x-draqen-stability: designed` | No handler exists for any of these operations. `tools/gen/routes` validates a designed fragment (names, types, `x-entitlement`) but emits no route, because the router refuses to boot with a route without a handler. Remove the marker in the unit that builds the handlers (F28-U09 for the platform endpoints, F28-U23 for `/mcp`); that unit also teaches the generator the path item `servers` override for the two root paths. |

Checked and unchanged: canonical names only (`x-permissions` lists, `x-cost` objects, `x-entitlement`, `x-slice`, `x-write-envelope`, `x-reveal-once`, `x-audit`, `x-draqen-paginated`); `x-internal` appears once, as the plain boolean `false` on `mcpRpc`; no YAML merge keys, aliases, tags, `$dynamicRef`, `$anchor`, `externalValue` or `externalDocs`.

Spectral on the merged files: 0 errors. New warning codes against the U78 baseline: `operation-description` (the block has no operation descriptions) and one `operation-success-response` (`mcpStreamNotSupported` answers only 405 by design).
