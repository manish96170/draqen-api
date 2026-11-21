# tools/codegen

Generators run by `dq gen` (F00 8.13). Each generator is a `main` package in its own folder:

| Folder | Reads | Writes |
|---|---|---|
| `routes/` | `contract/openapi.yaml` | `internal/gen/routes_gen.go`, `handlers_stub.go` |
| `eventcat/` | `docs/catalogs/events.md` + addenda | `internal/gen/eventcat/` |
| `permcat/` | `docs/catalogs/permissions.md` + addenda | `internal/gen/permcat/` |
| `registry/` | catalog JSON merge | `internal/gen/registry.json` |

Rules: deterministic and sorted output; `dq gen --check` (CI stage 3) fails on `git diff`. No generator output is edited by hand.
Contract merge lives in `tools/contract` (F28 8.2). Owner: F00 (generators), F28 (contract merge, SDKs).
