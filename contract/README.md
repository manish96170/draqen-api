# contract/

Per-module OpenAPI 3.1 fragments. The merged `openapi.yaml` and `openapi.public.yaml` are **generated in CI and never committed** (D-14); the UI and SDKs pin the contract version tag and download the merged file published by CI as a release artefact. CI lints the **merged** file: a fragment linted alone reports `oas3-unused-component` for every shared component it does not use itself.

**Status.** `_base.yaml` and `common.yaml` are real (F00-U56). The module fragments are still placeholders until each passes the paste check (F28-U39) and the drift check (F28-U37); until then section 4 of the owning feature doc in `../../docs/features/` is **normative** for that fragment. The switch date is recorded in `PASTE-LOG.md`. `platform.yaml` (F00-U04) is real and currently still carries local copies of some shared components (see "Known overlap").

## Roles of the files

| File | Role | Owner |
|---|---|---|
| `_base.yaml` | `info`, `servers` (`/v1`), global `security` and the `bearerAuth` scheme. The merge tool loads it first. | F00 |
| `common.yaml` | Shared components: schemas `Id`, `Problem`, `FieldError`, `PageInfo`, `GateFailed`, `MutationResult`; parameters; headers; error responses. | F00 |
| `<module>.yaml` | Paths and module-specific components of one module. | the module's feature |
| `operations.json` | Generated list of operation ids (F28-U01). Not hand edited. | F28 |
| `examples/` | Request and response examples per `<module>/<operationId>.<name>.json` (F28). | F28 |
| `conformance/` | Language neutral test vectors (F28-U38). | F28 |
| `breaking-allow.yaml` | Intentional breaking changes, CODEOWNERS approved. | F28 |

## Naming rule

One file per module: `<module>.yaml`, kebab-case, **one owner per file** (the feature that owns the module). Legacy names `f21-data.yaml` and `f22-audit-retention-security.yaml` break this rule and are listed for rename (candidates `import-sync-export.yaml` and `audit-retention-security.yaml`). The rename is **pending owner confirmation** (batch 2 question 4) and is not done in F00-U56.

## Using the shared components

A fragment `$ref`s the shared components and never redefines them:

```yaml
parameters:
  - { $ref: 'common.yaml#/components/parameters/First' }
  - { $ref: 'common.yaml#/components/parameters/After' }
```

Response refs (`common.yaml#/components/responses/...`) are the target form once the generator resolves them (see the open item below).

**Generator limit (open item):** the U04 routes generator resolves a response `$ref` only inside the same file (`response 401 $ref common.yaml#/... cannot be resolved locally`, reproduced in the U56 PR). Parameter and schema refs into `common.yaml` work. Until the generator (or the F28 merge) resolves response refs across files, a fragment that runs through the generator on its own writes the response inline with `schema: { $ref: 'common.yaml#/components/schemas/Problem' }`.

The merge tool (F28 8.2) rewrites these to `#/components/...` in the merged file; a dangling `$ref` fails the merge. A component name is unique across modules (F28 RULE-3): a module component that clashes is prefixed with the module name.

Parameters: `First` (default 50, max 250), `After`, `OrderBy`, `Filter`, `Include`, `Fields`, `Count`, `IncludeArchived`, `IdempotencyKey` (1..255), `WorkspaceHeader`. Each module narrows `OrderBy`, `Include` and `Fields` to its own values. **Pagination is forward only** (`first`/`after`, `page_info.has_next_page` and `end_cursor`); `Last` and `Before` are not offered (conventions section 4, X9). A list that needs backward paging adds them in its own fragment.

Responses: `Unauthorized`, `Forbidden`, `NotFound`, `ValidationFailed`, `Conflict`, `GateFailed`, `RateLimited`, `EntitlementRequired`, `Gone`, `Internal`. All use `application/problem+json` and declare the headers every response carries (`X-Request-Id`, `X-Draqen-Api-Version`, `X-Complexity`, the six `X-RateLimit-Requests-*` and `X-RateLimit-Complexity-*` headers). `Conflict` adds `Retry-After` (only `request_in_progress`, value 1); `RateLimited` adds `Retry-After` and the conditional `X-RateLimit-Endpoint-*` headers.

## Errors

`Problem.type` is `https://draqen.dev/errors/<code>`. `Problem.code` is an **open string** (clients tolerate unknown codes). `x-error-codes` on the `Problem` schema lists the cross-cutting codes with their default status; it is the input of the F28-U37 drift check and a test compares it with `apperr.AllCodes()`. Feature codes live in the owning fragment. `entitlement_required` is 403 by default (402 only through instance config `api.entitlement_status`, conventions X5 open).

**Gates (pending).** `GateFailed` models the current frozen `apperr.GateInfo` shape (`extensions.gate {rule_id, message, missing[]}`). The F06 section 4.3 payload (`gates[]`, `transition`, `prompt`, `gate_id`, `gate_type`) is **pending owner decision M04** and is not modelled.

## Contract extensions

Operation extensions are enforced by the routes generator (`tools/gen/routes`): `x-permissions`, `x-entitlement`, `x-cost`, `x-idempotent`, `x-module`, `x-auth`, `x-body-limit`, `x-timeout-ms`, `x-pin`, `x-visibility`, `x-audit`; an unknown `x-*` is an error. Contract-level extensions used by the lint and the SDK generators: `x-reveal-once`, `x-mints-secret` (the F28-U02 lint requires the minting checks), `x-escalation-check`, `x-write-envelope: issue-family|bare` and `x-slice`.

`x-write-envelope`: `issue-family` returns `{success, issue, last_sync_id}` (extend `MutationResult`); `bare` returns the resource and no `last_sync_id`. Issue-family writes also send the `Draqen-Sync-Id` header (replayed on idempotent replays).

## Known overlap (for F28-U01 and the extension-normalising unit)

**Owner decision pending (M01/M02 of the U56 review).** `platform.yaml` (U04, read-only in this unit) defines its own `bearerAuth`, `Problem`, `FieldError`, `GateFailed`, `PageInfo`, `MutationResult`, `First`, `After`, `IdempotencyKey`, headers and responses, with some different names (`Unauthenticated` for `Unauthorized`, `Workspace` for `WorkspaceHeader`) and `Last`/`Before`. F28 RULE-3 allows shared components only in `_base.yaml`/`common.yaml`, so the merge needs `platform.yaml` to drop its copies and `$ref` these. Deduplicating `platform.yaml` needs the U04 generator to resolve external response refs first (its `/health` 429 uses a local `RateLimited`), so both are one follow-up unit; not changed in U56.
