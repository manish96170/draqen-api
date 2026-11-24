# CI workflows

## platform-checks.yml

Generates `eventcat`, `permcat`, `registries` and `routes` first and only then runs `-check` (generated files are not committed), then build, vet, `make lint-lines`, all platform lints (`make lint-platform`, `migrationlint -base origin/main`), the bad-fixture job (`make lint-fixtures`: `tenantctxlint` and `cachekeylint` must fail on `testdata/pos`) and `go test -race`. The `dbtest` job runs `-tags dbtest` and removes test containers and volumes at the end. Run the same locally: `make gen-platform check-gen lint-platform lint-fixtures CATALOGS=<docs checkout>/docs/catalogs`.

### Docs catalogues (private repo)

The catalogues live in the private repo `manish96170/draqen-docs`. The pinned revision is the single line in `.github/docs-revision`; bump it in a PR when the catalogues change. Access:

1. Preferred: repository secret `DRAQEN_DOCS_READ_TOKEN`, a fine-grained personal access token (or GitHub App token) with read-only `Contents` access to `draqen-docs` only. The secret value is never committed or echoed; the job fails closed when it is empty. Secrets are not available to forked PRs, so those runs fail by design.
2. Alternative if no cross-repo secret is wanted: a read-only deploy key on `draqen-docs`, stored as a secret and passed as `ssh-key:` to `actions/checkout` (same pin, same path).
3. Alternative without any cross-repo access: vendor a snapshot of `docs/catalogs` (including `tools/merge.py`) into this repo and add a freshness check that fails when the snapshot differs from the pinned revision of the docs repo (run in a docs-side job or nightly with the token). Not applied: it duplicates the source of truth.

Actions are pinned by commit SHA (version in the trailing comment). `permissions` is `contents: read`; there is no `pull_request_target`.
