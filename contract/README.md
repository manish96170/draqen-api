# contract/

Per-module OpenAPI 3.1 fragments. The merged `openapi.yaml` and `openapi.public.yaml` are **generated in CI and never committed** (D-14); the UI and SDKs pin the contract version tag and download the merged file published by CI as a release artefact. CI lints the **merged** file: a fragment linted alone reports `oas3-unused-component` for every shared component it does not use itself.

**Status.** `_base.yaml` and `common.yaml` are real (F00-U56). The remaining module fragments are placeholders until each passes the paste check (F28-U39) and the drift check (F28-U37); until then section 4 of the owning feature doc in `../../docs/features/` is **normative** for that fragment. The switch date is recorded in `PASTE-LOG/` (one file per fragment). `platform.yaml` (F00-U04) is real and `$ref`s the shared components in `common.yaml` and `_base.yaml`.

## Roles of the files

| File | Role | Owner |
|---|---|---|
| `_base.yaml` | `info`, `servers` (`/v1`), global `security` and the `bearerAuth` scheme. The merge tool loads it first. | F00 |
| `common.yaml` | Shared components: schemas `Id`, `Problem`, `FieldError`, `PageInfo`, `GateFailed`, `MutationResult`; parameters; headers; error responses. | F00 |
| `<module>.yaml` | Paths and module-specific components of one module. | the module's feature |
| `operations.json` | Generated list of operations (F28-U01), written to `contract/out/`. Not hand edited, not committed. | F28 |
| `examples/` | Request and response examples per `<module>/<operationId>.<name>.json` (F28). | F28 |
| `conformance/` | Language neutral test vectors (F28-U38). | F28 |
| `breaking-allow.yaml` | Intentional breaking changes, CODEOWNERS approved. | F28 |

## Merge tool (F28-U01)

`dq contract merge` (or `make contract`) merges `_base.yaml`, `common.yaml` and the module fragments (sorted by file name) into `contract/out/openapi.yaml`, `openapi.json`, `openapi.public.yaml` and `operations.json`. `dq contract merge --check` (`make contract-check`) merges twice in memory and writes nothing. The output is deterministic (RULE-1) and never committed: `contract/out/` is git-ignored and CI publishes it as the `contract-merged` artefact. The output directory is `contract/out/` and not `contract/` because `dq gen`, the fragment tests and `spectral lint contract/*.yaml` read every `contract/*.yaml` and would take the merged file for a fragment; `-out` overrides it, and the loader skips `openapi.yaml` and `openapi.public.yaml` in the input directory.

Every failure is one line `E_...` and the run exits 1: `E_PATH_CONFLICT <path> <method> in <fileA>, <fileB>` (RULE-2), `E_OPERATION_ID_DUPLICATE`, `E_OPERATION_ID_MISSING`, `E_TAGS_MISSING`, `E_COMPONENT_CLASH <kind>/<name> in <moduleA>, <moduleB>` and `E_COMPONENT_REDEFINED` (RULE-3; a shared component of `_base.yaml` or `common.yaml` may be repeated only when deep-equal), `E_REF_DANGLING`, `E_REF_UNSUPPORTED`, `E_REF_CYCLE` (alias chains), `E_SECURITY_UNDEFINED`, `E_TAG_CONFLICT`, `E_BASE_MISSING`, `E_PARSE`, `E_YAML_TOO_COMPLEX`, `E_INPUT_TOO_LARGE`, `E_INPUT_REJECTED`. Root `webhooks` are merged like paths (conflicts, operationId, tags) and listed in `operations.json` with `"kind": "webhook"`. Input is bounded: 8 MiB per file, 64 MiB in total, regular files only, symlinks only when they resolve inside the input directory, and YAML aliases within an expansion budget (self-referencing aliases and alias bombs fail with `E_YAML_TOO_COMPLEX`). `$ref` and `discriminator.mapping` values must resolve (JSON pointers may cross arrays and use `~0`, `~1` and percent escapes); `./file.yaml` is the same as `file.yaml`. A local pointer outside `components` (for example `#/paths/~1x/get/responses/404`) is accepted and checked against the merged and the public file; a path or webhook that is a `$ref` to `components.pathItems` is resolved (cycle guarded) and its operations are indexed like inline ones. Components are read from regular files only: a FIFO or device named `*.yaml` is rejected before it is opened. The merged and the public file are validated for dangling references, links and mappings before they are written. The public file drops `x-internal: true` operations and every component no remaining operation reaches (RULE-5); security schemes stay.

The merge does not check extension names; `dq gen` does (`tools/gen/routes`, canonical names of B48-1). `developer-platform.yaml` is pasted (F28-U01, see `PASTE-LOG/` (one file per fragment)) and marked `x-draqen-stability: designed`: the generator validates it but emits no routes until its handlers exist.

## Naming rule

One file per module: `<module>.yaml`, kebab-case, **one owner per file** (the feature that owns the module). Legacy names `f21-data.yaml` and `f22-audit-retention-security.yaml` break this rule and are listed for rename (candidates `import-sync-export.yaml` and `audit-retention-security.yaml`). The rename is **pending owner confirmation** (batch 2 question 4) and is not done in F00-U56.

## Using the shared components

A fragment `$ref`s the shared components and never redefines them:

```yaml
parameters:
  - { $ref: 'common.yaml#/components/parameters/First' }
  - { $ref: 'common.yaml#/components/parameters/After' }
```

Response refs (`common.yaml#/components/responses/...`) resolve in the routes generator: either `#/components/responses/Name` in the same file or `file.yaml#/components/responses/Name` for a file in the same directory (no paths, no URLs, no symlinks leaving the directory), following alias chains up to 8 hops. Any other form, a malformed `$ref` value, a missing target or a cycle is an error. Request-body `$ref`s are not supported.

The merge tool (F28 8.2) rewrites these to `#/components/...` in the merged file; a dangling `$ref` fails the merge. A component name is unique across modules (F28 RULE-3): a module component that clashes is prefixed with the module name.

Parameters: `First` (default 50, max 250), `After`, `OrderBy`, `Filter`, `Include`, `Fields`, `Count`, `IncludeArchived`, `IdempotencyKey` (1..255), `WorkspaceHeader`. Each module narrows `OrderBy`, `Include` and `Fields` to its own values. **Pagination is forward only** (`first`/`after`, `page_info.has_next_page` and `end_cursor`); `Last` and `Before` are not offered (conventions section 4, X9). A list that needs backward paging adds them in its own fragment.

Responses: `Unauthorized`, `Forbidden`, `NotFound`, `ValidationFailed`, `Conflict`, `GateFailed`, `RateLimited`, `EntitlementRequired`, `Gone`, `Internal`. All use `application/problem+json` and declare the headers every response carries (`X-Request-Id`, `X-Draqen-Api-Version`, `X-Complexity`, the six `X-RateLimit-Requests-*` and `X-RateLimit-Complexity-*` headers). `Conflict` adds `Retry-After` (only `request_in_progress`, value 1); `RateLimited` adds `Retry-After` and the conditional `X-RateLimit-Endpoint-*` headers.

## Errors

`Problem.type` is `https://draqen.dev/errors/<code>`. `Problem.code` is an **open string** (clients tolerate unknown codes). `x-error-codes` on the `Problem` schema lists the cross-cutting codes with their default status; it is the input of the F28-U37 drift check and a test compares it with `apperr.AllCodes()`. Feature codes live in the owning fragment. `entitlement_required` is 403 by default (402 only through instance config `api.entitlement_status`, conventions X5 open).

**Gates (pending).** `GateFailed` models the current frozen `apperr.GateInfo` shape (`extensions.gate {rule_id, message, missing[]}`). The F06 section 4.3 payload (`gates[]`, `transition`, `prompt`, `gate_id`, `gate_type`) is **pending owner decision M04** and is not modelled.

## Contract extensions

Operation extensions are enforced by the routes generator (`tools/gen/routes`): `x-permissions`, `x-permissions-mode`, `x-entitlement`, `x-cost`, `x-idempotent`, `x-module`, `x-auth`, `x-body-limit`, `x-timeout-ms`, `x-pin`, `x-visibility`, `x-audit`; an unknown `x-*` is an error. Contract-level extensions used by the lint and the SDK generators: `x-reveal-once`, `x-mints-secret` (the F28-U02 lint requires the minting checks), `x-escalation-check`, `x-write-envelope: issue-family|bare` and `x-slice`.

`x-permissions` convention (lane A decision, Dec 10 2026; see `tools/gen/routes/README.md`): list every atom the operation can need. `x-permissions-mode: any|all` (default `all`) says whether one atom suffices or all are required; it is valid only with 2 or more atoms. `[none]` is for public operations (`x-auth: public` or `security: []`). `[authenticated]` is for operations any signed-in user may call (no atom, `x-auth: bearer`). Both stand alone in the list.

`x-write-envelope`: `issue-family` returns `{success, issue, last_sync_id}` (extend `MutationResult`); `bare` returns the resource and no `last_sync_id`. Issue-family writes also send the `Draqen-Sync-Id` header (replayed on idempotent replays).
