# tools/lint

CI lints of the platform kit (F00 U25). Each is a `go run` command with `-root` (default `.`); output is `file:line: rule: message`, exit 1 on findings, exit 2 on a tool or registry error. Only the standard library is used, plus `gopkg.in/yaml.v3` in visibilitylint. Test fixtures live in `<lint>/testdata/{pos,neg}`; every lint also has a `TestRepoClean` that runs it on this repository.

| Lint | Rules | Scope |
|---|---|---|
| `smallfiles` | F00 8.14: handler files <= 80 code lines, other files and tests <= 150, one exported handler per `handler_*.go`, `util*`/`helpers*` <= 3 funcs, functions fail > 100 (warn > 60), module file name prefixes | all `.go` except `internal/gen`, `*.pb.go`, `*.sql.go`, sqlc, `testdata` |
| `authzlint` | `decision-forge`, `atom-const`, `result-dropped` on the `authz.Authorizer` facade | non-test `internal/**` except `internal/platform/authz` |
| `visibilitylint` | a `SELECT` over a table registered in `internal/platform/visibility/entities.yaml` inside `internal/**/repo_*.go` must call `Compose` in the same function (`-- visibility:exempt <reason>` opts out) | `internal/**/repo_*.go` |
| `rawsqllint` | `guc` (only `internal/platform/db`), `platform-table` (only `internal/platform`), `sql-sink` (no inline SQL passed to Query/Exec outside the platform) | non-test `internal/**`, `cmd/**` |
| `clocklint` | RULE-25: `time.Now/Since/Until`, `math/rand`, random `uuid` constructors only in `internal/platform/{clock,ids}` | non-test `internal/**`, `cmd/**` |
| `flaglint` | seeded flags default off (`platform.` kill switches excepted), expired flags, undefined and computed flag keys | `db/migrations/**/*.sql`, non-test Go |

`entities.yaml` format (proposal, no registry file exists until U11): `version: 1` and `entities: [{entity, atom, tables}]`; unknown fields, duplicate tables and a non-dotted atom fail with exit 2. A missing file registers nothing; `-require-registry` makes it an error.

Allow-lists: `smallfiles.allow` (`path | reason: ... | owner: ...`, `-baseline N` prints the delta and fails on growth) and `lint.allow` for the other lints (`lint | path | reason: ... | owner: ...`). Both need CODEOWNERS approval and must shrink.

## CI wiring (documented, not applied; Makefile and workflows belong to a later unit)

```
go run ./tools/lint/smallfiles -baseline <rows at last release>
go run ./tools/lint/authzlint
go run ./tools/lint/visibilitylint
go run ./tools/lint/rawsqllint
go run ./tools/lint/clocklint
go run ./tools/lint/flaglint
```

Stage 1 (lint) of ci-cd.md runs them in this order; `dq lint` wraps the same commands. `tools/lint-lines` stays and `make lint-lines` still uses it until a later unit retargets the Makefile to `smallfiles`; both give identical results on this repository (304 files, 0 findings).
