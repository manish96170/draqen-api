# CI workflows

## platform-checks.yml

Regenerates `eventcat`, `permcat`, `registries` and `routes`, runs `-check` and then `git diff --exit-code internal/gen` (the generated files under `internal/gen` are committed, so regeneration must leave no diff), then build, vet, `make lint-lines`, all platform lints (`make lint-platform`, `migrationlint -base origin/main`), the bad-fixture job (`make lint-fixtures`: `tenantctxlint` and `cachekeylint` must fail on `testdata/pos`) and `go test -race`. The `dbtest-shard` jobs (a matrix of 4) run `-tags dbtest,eventcat` over a share of the packages each and remove test containers and volumes at the end; the `dbtest` job aggregates them. Run the same locally: `make catalog-check gen-platform check-gen lint-platform lint-fixtures`; `make test-db` also runs the `eventcat` tag.

### Docs catalogues (vendored snapshot)

The generators read `catalogs-snapshot/`, a vendored copy of `docs/catalogs` of the private docs repo with a `MANIFEST.json` (docs commit and file hashes). CI needs no cross-repo token and fork PRs work. `make catalog-check` fails only when manifest and files disagree. Update with `make catalog-sync DOCS=<docs checkout>`; see `tools/catsnap/README.md`.

The snapshot sits in the repository, so build caches holding generated catalogue packages expose nothing that the repository does not already hold.

The `dbtest` job is blocking: require the checks `platform-checks / generate-and-lint` and `platform-checks / dbtest` on pull requests and the merge queue (branch protection is not set by this PR). `dbtest` is the aggregate of the `dbtest-shard` matrix jobs and passes only when every shard passed, so the required check name does not change when shards are added. One job outgrew its 45 minute limit; each shard has `timeout-minutes: 40`. `tools/dbshard` assigns every package (`go list -tags dbtest,eventcat ./...`) to exactly one shard by weight (`tools/dbshard/weights.txt`, seconds per package; only balances, a package without a row still gets a shard), and each shard job first runs `dbshard -check` (every package once, no empty shard). The shard count is the matrix length. The two heaviest packages (`internal/platform/testkit/security`, `tests/roles`) outgrew a shard on their own (the first alone exceeded 35 minutes), so `tools/dbshard/split.txt` splits them by test into parts (a test belongs to the part its name hashes to, run with `go test -run`); `dbshard -check` fails on an empty part. Run one shard locally: `make test-db SHARDS=4 SHARD=0`. DB helpers fail instead of skipping under `DRAQEN_TEST_REQUIRE_DOCKER=1`. `tools/ci/docker-clean.sh` removes only `dq-*` and labelled test containers, and dangling 64-hex volumes when the disk is above 80 percent.

Actions are pinned by commit SHA (version in the trailing comment). `permissions` is `contents: read`; there is no `pull_request_target`.
