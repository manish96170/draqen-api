# draqen-api
Backend. See `../docs/` for product docs and ADRs. Local notes in `docs/`.
Status: docs only, no code yet.

Status: planning/prototype. See [Status and licence](#status-and-licence).

## Go module path (deviation)

The module path is `github.com/manish96170/draqen-api` (personal, generic product), not `github.com/draqen/draqen-api` as written in `docs/repo-layout.md`. The Go directive is `go 1.26.11` (a security patch floor: govulncheck reports standard-library vulnerabilities fixed up to go1.26.11; the minor 1.26 was forced by the OpenTelemetry dependency (`go.opentelemetry.io/otel/attribute`)).

## Platform interfaces (F00-U00)

`internal/platform/*` holds the frozen interfaces (`doc.go`, `iface.go`, `stubs.go` with panicking stubs named after the unit that replaces them). `internal/platform/testkit/fakes*.go` has in-memory fakes with compile-time `var _ Iface = (*Fake)(nil)` assertions. After U00 merges, signature changes are additive only (PR to F00 owners).

## dq CLI (F00-U26)

`go run ./cmd/dq <command>` (the Makefile wraps them). The public build links no database driver; `dq migrate` and `dq dev --dsn` exist only in the ops build (`go run -tags ops ./cmd/dq`), which links pgx through `internal/platform/migrate` (F28-U19, B52-5). The code is `internal/platform/devtool`. `dq gen --check` also fails on unexpected `*_gen.go` or "Code generated" files under `internal/gen`; it runs with `-mod=readonly` and works with `GOPROXY=off` once the modules are in the module cache (a cold cache needs the network once).

| Command | What it does |
|---|---|
| `dq gen [--check] [--catalogs dir]` | eventcat, permcat, registries and routes generators; `--check` writes nothing and exits 1 naming every stale or missing generator (CI `contract` job and `make check-gen`) |
| `dq lint [--base ref]` | every platform lint, all failures reported; spectral when installed |
| `dq dev [--stub] [--no-seed] [--reset] [--profile p] [--timeout 60s] [--dsn url [--allow-remote]]` | `deploy/compose/dev.yml` (Postgres+pgvector with the DEC-1 roles, MinIO, Mailpit), `migrate up`, first-time seed, server (air when installed), waits for `GET /v1/health`. The real server stops at start-up while ports are missing (WAVE1-BATCH11 open item 2): `dq dev` then prints the server output with the port list and fails. `--stub` serves `/v1/health` from a dev stub instead and says so |
| `dq up [--down [--volumes]]` | Floci in its own Compose project (`<project>-floci`, never the `dq dev` volumes; `--volumes` is the only way to remove its volume), arm64 zips, `dev-local` CDK deploy; exit 3 (open item) while `deploy/cdk` has no app |
| `dq migrate up\|down\|status\|repair\|new\|partitions` | the F00 8.6 runner, DSN from `DB_MIGRATE_DSN` only (any host: that is how deploys run it). `up` also extends the partitions of every registered table to its horizon after the files (on the owner connection; a failure fails the run) and `partitions` runs only that step. Outside STAGE dev/local/test (unset counts as dev) only `up`, `partitions`, `status` and `new` run (production is forward-only); `down`, `repair` and anything else are refused before any connection |
| `dq seed`, `dq explain-authz` | flag handling and dev-only guard; exit 3 (open item) until the seed generators (U27/U28) and a database backed authz engine are injected |

Every command that touches docker or a database (`dev`, `up`, `seed`, `explain-authz`, and `migrate` except `up`/`partitions`/`status`/`new`) refuses unless `STAGE` is dev, local, test or unset. `dq dev` ignores inherited `DB_*_DSN` variables and uses its own compose Postgres, or `--dsn` (every effective host, as pgx resolves it from the URL, a `host=` parameter, a comma list and fallbacks, must be a literal loopback IP or a unix socket (`localhost` is rewritten to `127.0.0.1` before anything connects, and the rewritten DSN is what the migration and the server get, so no name is resolved after the check); `service`, `passfile` and `hostaddr` are refused; another host needs `--allow-remote` and `STAGE=dev`); the server child also loses inherited `DB_*DSN*` and `DB_*_FILE` variables. The dev DSN is built with `net/url`, so `PG_USER`, `PG_PASSWORD` and `PG_DB` cannot leave their part of the URL, and it passes the same effective-host check as `--dsn`; every `*_PORT` must be a number, `HTTP_ADDR` must be a loopback address, and control characters in `PG_*` are refused (`dev` and `up`). Compose projects are `dq-dev-<slug>-<hash8>` and `dq-floci-<slug>-<hash8>` (hash of the checkout path); volumes of the old `draqen-dev` project are not reused. Every published port binds 127.0.0.1 and the server defaults to 127.0.0.1:8080. Exit codes: 1 failed, 2 usage, 3 open item. `DQ_COMPOSE_PROJECT` and the `PG_PORT`, `MINIO_PORT`, `MAILPIT_UI_PORT`, `FLOCI_PORT` variables let two checkouts run side by side.

## Licence

Proprietary, all rights reserved. A separate paid licence agreement is required to use, run, deploy, host, copy, modify or distribute this software. Reading the source for evaluation is allowed under the terms in [LICENSE](LICENSE) (DRAFT, pending legal review). Third-party components: see [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).

## Status and licence

This project is proprietary. The source is visible for review only; it is not open source and no open-source licence is granted. The licence in [LICENSE](LICENSE) is a draft that has not yet had legal review, and it may change. The software is provided as is, without warranty of any kind. Using, running, deploying, hosting or distributing it requires a separate paid licence agreement. Contributions are by invitation only, see [CONTRIBUTING.md](CONTRIBUTING.md). Report security issues as described in [SECURITY.md](SECURITY.md).
