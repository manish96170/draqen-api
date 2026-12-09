# Paste log: `integrations.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `integrations.yaml` | F20 section 4 | 2026-12-09 | the F20-U01 squash commit (draqen-docs source `F20-integrations-git-slack-teams.md` section 4) | not run (F28-U39) | not run (F28-U37) |

## integrations.yaml (F20-U01, 2026-12-09)

Source: `features/F20-integrations-git-slack-teams.md` section 4, the YAML block (40 operations, 36 schemas). The paste is not verbatim. Adaptations:

| Change | Why |
|---|---|
| Paths lose the `/v1` prefix; fragment `servers: [{url: /v1}]` | Same convention as `platform.yaml` and `rules.yaml`: the merged file declares `/v1` once. The URLs are unchanged. (`developer-platform.yaml` took the other route, absolute paths with a `servers: /` override, because it has two root paths; F20 has none.) |
| `x-permission` became `x-permissions` (list) | Canonical name (B48-1). |
| Prose `x-rate-cost: N` became `x-cost: { base: N }`; operations without it got `x-cost: { base: 1 }` (the section 4 intro: 1 per call unless noted) and the three provider edge operations `{ base: 0 }` | Canonical name; the generator and `operations.json` read `x-cost`. |
| `x-entitlement` added to every operation: `null` or a key. Values come from the section 6 table (`core`, `integrations_git`, `chat_integrations`) | F00-U74: the key is required. |
| `connectIntegration`, `updateIntegration`, `testIntegration`, `listProviderChannels` list every atom they can need; `connectIntegration` has `x-entitlement: null` | The atom and entitlement depend on the path `type` (git, slack, teams). OPEN: the extensions cannot express "by type" and the meaning of several atoms in `x-permissions` (all of, any of) is not decided; the handler (F20-U07) enforces the per-type choice. The operation description says so. |
| `tags: [integrations]` on every operation; root `tags` entry | The merge tool requires tags. |
| The three edge operations (`receiveIntegrationEvent`, `receiveChatCommand`, `receiveChatInteraction`) carry `x-auth: signed`, `x-permissions: []`, `x-idempotent: false`; the OAuth callback carries `x-auth: public`, `x-permissions: []` | They keep `security: []`; the generator needs the auth mode and an empty list. `signed` is the provider signature (section 4 intro). `previewChannelRoute` (a dry run) is `x-idempotent: false` too. |
| Local `First`, `After`, `IdempotencyKey`, `Problem` (response and schema) and `PageInfo` removed; references point to `common.yaml#/components/...`. `"402"`, `"403"`, `"404"`, `"422"` refs of the local `Problem` response became the matching common responses (`EntitlementRequired`, `Forbidden`, `NotFound`, `ValidationFailed`) | Shared components are never redefined (F28 RULE-3). The local `Problem.code` enum is not copied: `Problem.code` is an open string, feature codes (`integration_auth_failed`, `integration_host_blocked`, `integration_tls_failed`, `provider_error`, `repo_link_ambiguous`, `chat_audience_external`) are named in the response descriptions. |
| Parameter `IssueId` renamed `IntegrationIssueId` | Component names are unique across fragments; `IssueId` belongs to the issues fragment. |
| Inline 4xx and 5xx responses of non-edge operations gained `application/problem+json` content with `common.yaml#/components/schemas/Problem` | The conventions require problem+json on every error. Edge operations stay as written (provider facing). |
| `updateChannelRoute` request: `expected_version` also declared under `properties` | The block listed it under `required` only (a schema defect). |
| The form media type is written `"application/\x78-www-form-urlencoded"` (YAML escape) | `TestFragmentsUseOnlyCanonicalNames` (tools/gen/routes, lane A) scans raw text for `x-` names and reads the media type as an unlisted extension. OPEN for lane A: anchor the regex so a name after `/` is ignored; then the escape can go. |
| Descriptions and summaries with a comma, colon or brace are quoted; `info` carries a description; `x-draqen-stability: designed` | A comma in an unquoted flow value read as an extra key. No handler exists yet, so `tools/gen/routes` validates the fragment and emits no routes. Remove the marker in the unit that builds the handlers (F20-U07 first). |

Checked and unchanged: canonical names only; no YAML merge keys, aliases, tags, `$dynamicRef`, `$anchor`, `externalValue`, `externalDocs`, `x-internal`; `x-rate-limit` not used.

Also added with the paste (F20-U01 files):
- `internal/integrations/api/types*.go`: request and response structs for every schema and every inline operation body (written once from the contract; there is no DTO generator yet). `types_test.go` keeps each struct equal to its schema (field names, and required equals no `omitempty`) and decodes the examples with `DisallowUnknownFields`.
- `contract/examples/integrations/<operationId>.<request|response-NNN>[.<label>].json`: 36 examples, validated against the schema of their operation by `contract/integrations_examples_test.go` (jsonschema 2020-12, format assertions on).
- `contract/integrations_ops_test.go`: 40 operations, tags, extension presence, permission and entitlement keys exist in the catalogue snapshot, the Integration schema carries no secret, secret inputs are `writeOnly`.

OPEN (owner): (1) the `x-permissions` convention for operations whose atom depends on a path value, and for several atoms (all or any); (2) `x-entitlement` for those operations (`null` today); (3) the SDK path convention (relative to `/v1` here, absolute with a servers override in `developer-platform.yaml`); (4) the conventions X5 status of `entitlement_required` (the `402` responses use the shared `EntitlementRequired`, 403 by default).
