# tools/lint

CI lints of the platform kit (F00 U25). Each is a `go run` command with `-root` (default `.`); output is `file:line: rule: message`, exit 1 on findings, exit 2 on a tool or registry error. Only the standard library is used, plus `gopkg.in/yaml.v3` in visibilitylint; `lintkit` holds the shared exception-list and import-resolution code. Calls and types are resolved through each file's imports and declared locals (dot and aliased imports and shadowing are handled); a receiver whose type is declared in another file is matched by name, a documented limit. Test fixtures live in `<lint>/testdata/{pos,neg}`; every lint also has a `TestRepoClean` that runs it on this repository.

| Lint | Rules | Scope |
|---|---|---|
| `smallfiles` | F00 8.14: handler files <= 80 code lines, other files and tests <= 150, one exported handler per `handler_*.go`, `util*`/`helpers*` <= 3 funcs, functions fail > 100 (warn > 60), module file name prefixes | all `.go` except `internal/gen`, `*.pb.go`, `*.sql.go`, sqlc, `testdata` |
| `authzlint` | `handler-no-authz` (F00 2.2: every `handler_*.go` calls `Require` or `Can`, or carries `//authz:public <reason>`), `decision-forge`, `atom-const`, `result-dropped` on the `authz.Authorizer` facade | non-test `internal/**` except `internal/platform/authz` |
| `visibilitylint` | a read of a table registered in `internal/platform/visibility/entities.yaml` must use a used `Compose(ctx, q, req)` result in the same `repo_*.go` function, or carry a `visible_*` predicate in its `db/queries/**/*.sql` (sqlc) query (`-- visibility:exempt <reason>` opts out) | `internal/**/repo_*.go`, `db/queries/**/*.sql` |
| `rawsqllint` | `guc` (only `internal/platform/db`), `platform-table` (only `internal/platform`), `sql-sink` (no inline or variable-held SQL passed to Query/Exec anywhere except `internal/platform/{db,migrate,sqlb}`) | non-test `internal/**`, `cmd/**` |
| `systemrolelint` | `system-tenant-table` (F00 U60: SQL reachable from a callback that runs as `draqen_system`, i.e. a function literal passed next to `TxOptions{System: true}` or a same-package function returning one, names a table with ROW LEVEL SECURITY in `db/migrations/**/*.sql` that `draqen_system` has no grant on; tenant data belongs to the `draqen_app` step of `db.Claim`), `role-switch` (a statement `SET [LOCAL] ROLE`, `RESET ROLE` or `SET SESSION AUTHORIZATION` outside `internal/platform/db`). Callees are followed by name inside a package; wrappers that take the system options as a parameter are not seen; grants through `ALL TABLES IN SCHEMA` or a `DO` block are not read | non-test `internal/**`, `cmd/**` |
| `visibilitytestonly` | `test-only-constructor`: `visibility.TestOnly*` (test-support constructors of the composed predicate) only in `_test.go` files, `internal/platform/visibility` and `internal/platform/testkit`; no dot import of the visibility package | all `.go` except `testdata` |
| `clocklint` | RULE-25: `time.Now/Since/Until`, `math/rand`, random `uuid` constructors only in `internal/platform/{clock,ids}` | non-test `internal/**`, `cmd/**` |
| `flaglint` | seeded flags default off (only the four F00 section 13 operational switches excepted; any PostgreSQL true form counts), expired flags (full timestamp), undefined and non-constant flag keys, flags guarding authz or entitlement calls | `db/migrations/**/*.sql`, non-test Go |
| `providerimports` | F27 I59, portability.md 7.4: provider SDK imports (`github.com/aws/`, `cloud.google.com/go`, `google.golang.org/api`, `github.com/oracle/oci-go-sdk`, `github.com/Azure/`, `github.com/minio/`), `events.APIGatewayV2*` selectors and `os.Getenv`/`os.LookupEnv` of `AWS_`, `GOOGLE_`, `OCI_` literals only in packages listed in `tools/lint/providerimports/allow.txt`; tests count like any file; an allow entry that covers nothing fails | all `.go` except `testdata`, `node_modules`, `.git` |
| `migrationlint` | `fk-module-order`: a foreign key (inline `REFERENCES` or `ADD CONSTRAINT ... FOREIGN KEY`) must reference a table of the same module, of `platform`, or of a module in the file's `depends` closure that runs earlier in `modules.yaml`; a `platform` file may reference only `platform` tables (the key belongs in the later module, as an `ALTER` with `NOT VALID`). The other rules are in the command's package comment | `db/migrations/**/*.sql` |

`entities.yaml` format (proposal, no registry file exists until U11): `version: 1` and `entities: [{entity, atom, tables}]`; unknown fields, duplicate tables and a non-dotted atom fail with exit 2. A present registry with no entities is an error. A missing file registers nothing until U11 lands; `-require-registry` makes it an error and must be added to the CI command as soon as U11 is merged.

Allow-lists: `smallfiles.allow` (`path | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD`, a file-level cap) and `lint.allow` (`lint | path | site: FUNC | id: FINDING | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD`, lint is `authzlint`, `rawsqllint` or `clocklint`; any other name, including `flaglint` and `visibilitylint`, which do not read the list, is an error). Every field is mandatory. A `lint.allow` row covers only its finding id (clocklint: the banned selector such as `time.Now`; authzlint and rawsqllint: the rule) inside its function (`Name` or `Recv.Name`, `-` outside a function) of its file, at most N times. A different finding in the same file, another function or an extra occurrence is reported, and an approved finding that no longer occurs (stale) fails the lint. A row past its `expires` date fails the lint; the date is judged against the UTC day of `internal/platform/clock`. A row needs an existing path and no duplicate. Both need CODEOWNERS approval. `tools/lint/allow.baseline` (`<list> <rows>`) holds the approved row counts; every lint that reads a list fails when it has more rows (`smallfiles -baseline N` overrides the number).

`typedkit.ReviewedStartup` rows (read by `tenantctxlint` and `cachekeylint`) are checked when the lint loads: a row needs reason, owner and an unexpired date, its function must exist, and it counts as startup code only while the function has no caller and is never used as a value; any caller makes the row stale and fails the lint (exit 2).

## CI wiring (documented, not applied; Makefile and workflows belong to a later unit)

```
go run ./tools/lint/smallfiles
go run ./tools/lint/authzlint
go run ./tools/lint/visibilitylint            # add -require-registry once U11 lands
go run ./tools/lint/rawsqllint
go run ./tools/lint/clocklint
go run ./tools/lint/flaglint
```

Stage 1 (lint) of ci-cd.md runs them in this order; `dq lint` wraps the same commands. `tools/lint-lines` stays and `make lint-lines` still uses it until a later unit retargets the Makefile to `smallfiles`; both give 0 findings on this repository. `lint-lines` does not resolve import aliases or implement the one-handler, name and dumping-ground rules, and can panic on a handler file with a non-selector parameter type; `smallfiles` does.

Each allow-list also reads per-lane files `<list>.d/<lane>.txt` (for example `lint.allow.d/B.txt`, `providerimports/allow.d/E.txt`) with the same row format; a lane adds rows only to its own file. A row may not repeat across files and the approved row count in `allow.baseline` covers the sum.
