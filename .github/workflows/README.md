# CI workflows

## Test selection and the scheduled full run (testing guide)

Pull requests can run only the tests a change can affect. **It ships in SHADOW mode: everything still runs on every PR**, and each PR only reports what it would have skipped. A scheduled FULL pipeline checks everything twice a day and is report-only. The rules live in `tools/ci/impact` (Go, unit-tested), not in workflow YAML.

### Modes: shadow first

The repo variable `CI_IMPACT_MODE` picks the mode (`tools/ci/impact -mode`; unset means `shadow`):

- `shadow` (default): the tool computes the real decision and writes it to the job summary ("Would skip: ...", the rule per file), the job output `computed` and the artifact `impact-plan-<workflow>` (the miss log). Every gating output is true, so every suite runs exactly as before.
- `select`: the computed decision is enforced. Flip it by setting `CI_IMPACT_MODE=select` once the zero-miss criteria are met: about 30 PRs or one week in shadow where no PR would have skipped a suite that failed (compare the summaries and the miss log with the PR results).
- `full`: roll back. Set `CI_IMPACT_MODE=full` (or delete the variable to return to shadow). An unknown value also runs everything.

In select mode `build-arm64` (needs `unit`) is skipped on PRs that skip `unit`, for example docs-only PRs; in shadow mode it runs because `unit` runs.

The rest of this section describes the computed decision, which is what select mode enforces.

### How selection works

- Both `ci.yml` and `platform-checks.yml` start with a `select` job (composite action `.github/actions/select`, which runs `go run ./tools/ci/impact`). Its job summary is the **shadow report**: which suites run, which are skipped, and the rule that decided, per changed file.
- With `select` it outputs `full`, `run_unit`, `run_dbtest`, `run_contract`, `run_lint`, `run_security`, `run_lockorder` and `unit_packages`. `lint`, `generate-and-lint` and `security` always run. The heavy jobs (`unit`, `dbtest-shard`, `contract`, the full-repo lockorder test) are gated by their flag. `unit` and the tests step of `generate-and-lint` only run `unit_packages` (`make test TEST_PKGS=...`, `./...` on a full run).
- A skipped job counts as passing for a required check. The aggregate `dbtest` job still runs on every event (`if: always()`): it passes when the shards passed, or when the selection skipped them on purpose and they are skipped; it fails when `select` failed or a shard that had to run did not pass. Never leave a required check missing or pending: if you add a gate, keep that shape.
- Changed Go packages are expanded to everything that imports them (`go list -json` under the tag sets `""`, `dbtest,eventcat`, `ops`, `integration`, `s3emu`, `red`; tests' imports count). A file in `testdata/` or an embedded file belongs to its package.

| Change | Runs |
|---|---|
| docs and markdown (not `contract/`, not `CLAUDE.md`), lint config, `deploy/cdk`, `deploy/compose` | lint, security (and `cdk-synth` by its own filter) |
| `CLAUDE.md` | plus `tools/agentdocs` |
| `contract/**` | contract job, unit of `contract`, `tools/contract`, `tools/gen/routes`, `cmd/dq`, `cmd/internal/boot` |
| `db/migrations/**` (not `modules.yaml`), `db/queries/**`, `deploy/sql/**` | all dbtest shards, unit of `tools/lint`, `internal/platform/migrate`; role, definer and migration lints (`generate-and-lint`) |
| `deploy/examples/**` | unit of `internal/platform/runtimecfg` |
| Go code | unit of the changed packages and their dependents plus `./tools/...`; dbtest shards and the lockorder full test only if an affected package is under `internal/`, `tests/` or `tools/lint` (lockorder: `internal/`, `tools/lint`, `tests/lockorder`); contract job if `contract`, `tools/contract`, `tools/gen` or `cmd/dq` is affected |
| FULL: `internal/platform/db/**`, `internal/platform/testkit/**`, any `modules.yaml`, `go.mod`, `go.sum`, `.github/**`, `Makefile`, `.tool-versions`, `tools/ci/**`, `tools/dbshard/**`, `catalogs-snapshot/**`, `schemas/**` | everything |

### The full-run fallback rule

Anything not covered by a rule runs everything: a path no rule and no Go package owns (a new top-level directory, a new root file), a deleted package, no changed files, any error of the selector (git, `go list`, a package that does not load). The selector never fails the job: it answers an error with a full run. A new unmapped path therefore costs time, never coverage.

`push` to `main`, `merge_group`, `workflow_dispatch` and `schedule` always run everything.

### Force a full run on a pull request

Add the label `ci:full` (the workflows also trigger on `labeled`/`unlabeled`, so the run restarts), or put the token `[ci full]` in any commit message of the PR, or run the workflow with `workflow_dispatch` on the branch. Use it when a change reaches further than the dependency graph shows (a test that reads a file by path, a script, a tool that runs a binary).

### Scheduled full pipeline (report-only)

`ci.yml` and `platform-checks.yml` both have `schedule: "0 3,18 * * *"`: 03:00 and 18:00 UTC, so two full runs a day, never more than 15 hours apart (cron cannot express an exact 15 hour cadence; the gaps are 15 and 9 hours). On a schedule event the selection is always full, so the run includes all unit tests, all dbtest shards, contract, security and `integration-floci`. The scheduled run has its own concurrency group, so a push to `main` does not cancel it.

`full-scheduled.yml` runs when one of them finishes (`workflow_run`), reads the newest finished scheduled run of both with the GitHub API, and:

- red: opens or updates ONE issue titled `Scheduled full pipeline failing` (label `scheduled-full`, created if missing) with the failing jobs, the run URL and the commits since the last green scheduled run (the suspects). It updates in place and comments only when the failing runs change;
- green again: comments and closes the issue.

It never gates a merge, does not run on pull requests, uses only `GITHUB_TOKEN` with `issues: write, contents: read, actions: read`, and has no checkout of untrusted code. Dry run: `workflow_dispatch` on `full-scheduled` (default `dry_run: true`), or `GITHUB_REPOSITORY=<owner/repo> DRY_RUN=1 tools/ci/scheduled-report.sh`. `tools/ci/scheduled-report-selftest.sh` tests the logic against a fake `gh`.

### What authors must do

- Never add path-specific skips or `if:` path filters by hand. Change `tools/ci/impact` (rules in `rules.go`, tests in `classify_test.go`) so every session gets the same decision.
- A new top-level directory, root file or build tag needs a rule (or a row in `tagSets` of `graph.go`) in `tools/ci/impact`, with a test. Until then it runs everything, which is safe but slow.
- A test that reads a file outside its package must be covered by a rule that names that path (see `deploy/examples/**`), or the PR runs everything.
- A red scheduled run is everyone's problem: the commit list in the issue names suspects. Look first if one is yours; do not wait for the owner.

## contract-release.yml

On every `push` to `main` (never on pull requests, never on forks: the job needs `github.repository == 'manish96170/draqen-api'`) it runs `go run ./cmd/dq contract merge` and uploads `contract/out/openapi.yaml` as the asset of a GitHub release tagged `contract-v<YYYYMMDD>-<short sha>` (UTC date, 7 character sha). The tag is the contract version `draqen-ui` pins; the job summary prints it. It is a prerelease and is not marked latest. If the tag already exists (a re-run) the job skips and says so. Only this job has `contents: write`; it uses `GITHUB_TOKEN` through `gh release create`, nothing else is uploaded, and runs are serialized (`concurrency: contract-release`, no cancel). A change to `.github/**` already runs everything in `tools/ci/impact`, so no impact rule is needed.

## platform-checks.yml

Regenerates `eventcat`, `permcat`, `registries` and `routes`, runs `-check` and then `git diff --exit-code internal/gen` (the generated files under `internal/gen` are committed, so regeneration must leave no diff), then build, vet, `make lint-lines`, all platform lints (`make lint-platform`, `migrationlint -base origin/main`), the bad-fixture job (`make lint-fixtures`: `tenantctxlint` and `cachekeylint` must fail on `testdata/pos`) and `go test -race`. The `dbtest-shard` jobs (a matrix of 4) run `-tags dbtest,eventcat` over a share of the packages each and remove test containers and volumes at the end; the `dbtest` job aggregates them. Run the same locally: `make catalog-check gen-platform check-gen lint-platform lint-fixtures`; `make test-db` also runs the `eventcat` tag.

### Docs catalogues (vendored snapshot)

The generators read `catalogs-snapshot/`, a vendored copy of `docs/catalogs` of the private docs repo with a `MANIFEST.json` (docs commit and file hashes). CI needs no cross-repo token and fork PRs work. `make catalog-check` fails only when manifest and files disagree. Update with `make catalog-sync DOCS=<docs checkout>`; see `tools/catsnap/README.md`.

The snapshot sits in the repository, so build caches holding generated catalogue packages expose nothing that the repository does not already hold.

The `dbtest` job is blocking: require the checks `platform-checks / generate-and-lint` and `platform-checks / dbtest` on pull requests and the merge queue (branch protection is not set by this PR). `dbtest` is the aggregate of the `dbtest-shard` matrix jobs and passes only when every shard passed, so the required check name does not change when shards are added. One job outgrew its 45 minute limit; each shard has `timeout-minutes: 40`. `tools/dbshard` assigns every package (`go list -tags dbtest,eventcat ./...`) to exactly one shard by weight (`tools/dbshard/weights.txt`, seconds per package; only balances, a package without a row still gets a shard), and each shard job first runs `dbshard -check` (every package once, no empty shard). The shard count is the matrix length. The two heaviest packages (`internal/platform/testkit/security`, `tests/roles`) outgrew a shard on their own (the first alone exceeded 35 minutes), so `tools/dbshard/split.txt` splits them by test into parts (a test belongs to the part its name hashes to, run with `go test -run`); `dbshard -check` fails on an empty part. Run one shard locally: `make test-db SHARDS=4 SHARD=0`. DB helpers fail instead of skipping under `DRAQEN_TEST_REQUIRE_DOCKER=1`. `tools/ci/docker-clean.sh` removes only `dq-*` and labelled test containers, and dangling 64-hex volumes when the disk is above 80 percent.

Actions are pinned by commit SHA (version in the trailing comment). `permissions` is `contents: read`; there is no `pull_request_target`.
