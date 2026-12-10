# draqen-api: agent guide

Source of truth for coding agents. `AGENTS.md` is a symlink to this file (a test in `tools/agentdocs` fails if it is not). Edit only `CLAUDE.md`.

The full parallel-work guide lives in the docs repo at `docs/build/PARALLEL-LANES.md`. Read it; this file does not repeat it.

## Repo map
- `cmd/` binaries (`dq` dev tool, lambda, worker, scheduler); `cmd/internal/boot` wires modules.
- `internal/<module>/` one feature module each (handlers, services, repos, `registry/`); `internal/platform/` shared kit (F00); `internal/gen/` generated code.
- `contract/` OpenAPI fragments (`<module>.yaml`), merged by `dq contract merge`; `contract/PASTE-LOG/` one file per fragment.
- `db/migrations/<module>/` per-module migrations; `db/migrations/modules.yaml` lists the module order.
- `tools/gen/*` generators, `tools/lint/*` platform lints, `tools/lint-lines`, `tools/ci` scripts, `catalogs-snapshot/` vendored docs catalogues.
- `sdk/`, `deploy/`, `perf/`, `tests/`, `testdata/`.

## Lane model
Work is split into six lanes. Package ownership follows the feature id (`internal/<module>`, see `.github/CODEOWNERS`).

| Lane | Area | Features |
|---|---|---|
| A | platform, infra, SDKs, billing | F00, F25, F27, F28 |
| B | identity and issues core | F01-F05 |
| C | workflow, views, triage, cycles | F06-F09, F11 |
| D | planning, docs, KB, customers | F10, F12-F14 |
| E | desk, automation, integrations | F15-F20 |
| F | data, analytics, UI shell, translation | F21-F24, F26, F29 |

## Rules
- One unit per PR. Read the unit row in the feature doc first; branch `<type>/<unit-id>-<slug>`.
- Edit only your lane's `internal/<module>` packages, `contract/<module>.yaml` and `db/migrations/<module>/`. Do not rewrite shared files outside your lane; if a shared file must change, ask lane A.
- Only lane A edits `db/migrations/platform` and `tools/gen/*`.
- A migration version must be strictly greater than the newest in its module on `origin/main` (`migrationlint -base origin/main`). Use a real `YYYYMMDDHHMMSS` timestamp whose hour band is `HH = lane_index*4 + {0..3}` (A=0 .. F=5), so lanes never collide.
- Never hand-edit generated files (`internal/gen/*`, `contract/out`). Change the source and run `make gen-platform`.
- A new module adds `internal/platform/register_<module>.go` (init calls `register`), its own CODEOWNERS lines and a `contract/PASTE-LOG/<fragment>.md`; it does not edit a shared list.
- Allow-lists are split per lane: add rows only to your lane file `allow.d/<lane>.txt` (`tools/lint/lint.allow.d/`, `smallfiles.allow.d/`, `tools/lint-lines/allow.d/`, `tools/lint/providerimports/allow.d/`), never to the base file. Security-suite definer and view inventories live in `internal/platform/testkit/security/inventory_<module>_test.go` (one file per schema).
- Lints must be added without editing counts: `internal/platform/devtool` tests assert lint names, not a number.
- Commits are Conventional Commits `type(scope): summary` with footer `Unit: <id>`. Never push to `main`.

## Commands
- `make test` unit tests (race, shuffle, short); `make test-db` dbtests (docker, 20-25 min per shard; CI runs 4 shards in parallel, `make test-db SHARDS=4 SHARD=0` runs one, see `tools/dbshard`).
- `make lint-platform` (migrationlint needs `origin/main`), `make lint-lines`, `make catalog-check`.
- `make gen-platform` then `make check-gen` (same as `dq gen`, `dq gen --check`).
- `make lint-golangci`: golangci-lint v2.15.0 (`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`).
- Before a PR: gofmt, `go vet ./...`, the targets above, `go test -race -shuffle=on -p 4 ./...`.

## Repo lints
- Files <= 150 code lines (`handler_*.go` <= 80), functions <= 60 preferred (hard cap 100). Tests count too.
- In `internal/<module>/` file names are `handler_`, `service_`, `repo_`, `module`, `ports`, `types`, `errors`, `doc` or `*_test`.
- No `util.go` or `helpers.go` dumping grounds. Typed lints (tenantctx, cachekey, lockorder, neon) need generated code present.

## CI quirks
- GitHub Actions sometimes does not start on a push: push one empty commit, once.
- gitleaks flags fake secrets in fixtures: assemble them at run time (string concatenation), never literal.
- golangci-lint, gosec and staticcheck findings often show only in CI; run v2.15 locally when you can.
- The `dbtest` job is 4 parallel shards (`dbtest-shard`); the slowest takes about 20-30 minutes. Do not stack pushes while it runs.
- Merge only on green CI and after an independent review. Do not approve deploy jobs.

## Hygiene (public repo)
- No secrets, tokens, employer or customer names, account ids, or absolute local paths in code, docs, commits or PR text.
- Commit with your own noreply identity; check `git log --format='%ae %ce'` before pushing.
- Scratch: per-agent `GOCACHE`, `GOMODCACHE` and `TMPDIR` in a scratch dir, removed when done.
- Docker: use your own container name prefix, remove by exact name with `-v`, never `docker system prune` or `volume prune`.
- Use `go test -p 4` (dbtests `-p 1`), no stress loops, stop when free disk is under 25 GB.
