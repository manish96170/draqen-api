.DEFAULT_GOAL := help
COMPOSE := docker compose -f deploy/compose/docker-compose.yml --env-file deploy/compose/.env
FUNCTIONS := lambda worker scheduler
GOFLAGS_ARM := GOOS=linux GOARCH=arm64 CGO_ENABLED=0

.PHONY: help lint lint-lockorder-full lint-golangci lint-lines lint-platform lint-fixtures lint-fixtures-mutations lint-gen-absent catalog-sync catalog-check gen-platform check-gen contract contract-check dq-lint dev floci test test-db build-arm64 gen up down migrate seed docker-clean-volumes vacuous-jobs-guard vacuous-jobs-selftest check-zip-size cdk-install cdk-test cdk-synth

help:
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/ -/'

lint: lint-lines lint-platform ## gofmt, vet, golangci-lint, small-files rule, platform lints (run gen-platform first)
	@test -z "$$(gofmt -l . | grep -v '^internal/gen/')" || (gofmt -l .; exit 1)
	go vet ./...
	golangci-lint run

lint-lines: ## small-files rule (handlers <= 80, others <= 150)
	go run ./tools/lint-lines

# Catalogue directory: the vendored snapshot of the docs repo catalogues (see tools/catsnap/README.md).
CATALOGS ?= catalogs-snapshot
LINT := go run ./tools/lint

gen-platform: ## generate eventcat, permcat, registries, routes (CATALOGS=<docs>/docs/catalogs); same as gen
	go run ./cmd/dq gen --catalogs $(CATALOGS)

check-gen: ## generated files are present and current (dq gen --check)
	go run ./cmd/dq gen --catalogs $(CATALOGS) --check

contract: ## merge contract/*.yaml into contract/out (openapi.yaml, openapi.public.yaml, openapi.json, operations.json; never committed)
	go run ./cmd/dq contract merge

contract-check: ## merge twice in memory, fail on a conflict, a dangling $ref or non-deterministic output
	go run ./cmd/dq contract merge --check

lint-platform: ## platform lints; migrationlint needs origin/main (BASE=<ref>)
	$(LINT)/smallfiles
	$(LINT)/authzlint
	$(LINT)/visibilitylint -require-registry
	$(LINT)/rawsqllint
	$(LINT)/clocklint
	$(LINT)/flaglint
	$(LINT)/tenantctxlint
	$(LINT)/cachekeylint
	$(LINT)/lockorderlint
	$(LINT)/neonlint
	$(LINT)/providerimports
	$(LINT)/visibilitytestonly
	$(LINT)/systemrolelint
	$(LINT)/migrationlint -base $(or $(BASE),origin/main)

# Compiled lints must exit 1 with the expected rule on the bad fixtures and 0 on the clean ones; build or tool errors fail.
lint-fixtures: ## tenantctxlint, cachekeylint, lockorderlint and neonlint must fail on their bad fixtures
	tools/ci/lint-fixtures.sh

lint-fixtures-mutations: ## every mutation of lint-fixtures.sh must fail it (prints the kill list)
	tools/ci/lint-fixtures-mutations.sh

lint-gen-absent: ## typed lints fail closed on a copy without generated code and pass once it is generated
	tools/ci/gen-absent-check.sh

vacuous-jobs-guard: ## CI jobs that verify nothing yet need a live row in tools/ci/vacuous-jobs.allow
	tools/ci/vacuous-jobs.sh

vacuous-jobs-selftest: ## the guard fails on missing or expired rows and passes on valid ones (VACUOUS_MUTANT=... must fail it)
	tools/ci/vacuous-jobs-selftest.sh

# One timeout for local and CI unit runs: Go's default 10m is too tight for the race detector on a loaded runner.
GO_TEST_TIMEOUT ?= 30m

# CI passes the packages picked by tools/ci/impact on pull requests; every other event and local runs test ./...
TEST_PKGS ?= ./...

test: ## unit tests (race, shuffle, -short); TEST_ARGS adds flags (CI passes -coverprofile), TEST_PKGS limits the packages
	go test -race -shuffle=on -short -timeout $(GO_TEST_TIMEOUT) $(TEST_ARGS) $(TEST_PKGS)

lint-lockorder-full: ## lockorderlint package tests without -short: whole-module analysis and mutations of real callers (about 4 min)
	go test -race -count=1 -timeout $(GO_TEST_TIMEOUT) ./tools/lint/lockorderlint

catalog-sync: ## refresh catalogs-snapshot from a docs checkout (DOCS=<docs repo checkout>)
	go run ./tools/catsnap sync -docs "$(DOCS)"

catalog-check: ## manifest and files of catalogs-snapshot agree (does not contact the docs repo)
	go run ./tools/catsnap check

test-db: ## dbtest and eventcat suites (docker required; fails instead of skipping); SHARDS=N SHARD=I runs shard I (0-based) of N, see tools/dbshard
	DRAQEN_CATALOGS=$(abspath $(CATALOGS)) DRAQEN_TEST_REQUIRE_DOCKER=1 SHARDS=$(SHARDS) SHARD=$(SHARD) tools/ci/test-db.sh

build-arm64: ## Lambda zips for provided.al2023 arm64 into bin/
	@mkdir -p bin
	@for f in $(FUNCTIONS); do \
	  $(GOFLAGS_ARM) go build -tags eventcat -trimpath -ldflags="-s -w" -o bin/$$f/bootstrap ./cmd/$$f && \
	  (cd bin/$$f && zip -q -j ../$$f.zip bootstrap); \
	done

check-zip-size: ## Lambda zip budgets in bin/ (lambda 25 MiB, worker 20 MiB, scheduler 10 MiB); the script is self-tested first
	tools/ci/zipsize-selftest.sh
	tools/ci/zipsize.sh bin

gen: gen-platform ## codegen: routes, eventcat, permcat, registries (sqlc and SDK stubs join when their generators exist)

dq-lint: ## dq lint: every platform lint, all failures reported (BASE=<ref> for migrationlint)
	go run ./cmd/dq lint --base $(or $(BASE),origin/main)

dev: ## dq dev: compose stack, migrate, seed, server, wait for /v1/health (DQ_FLAGS="--stub" while ports are missing)
	go run -tags ops ./cmd/dq dev $(DQ_FLAGS)

floci: ## dq up: Floci, arm64 zips, dev-local deploy; FLOCI_DOWN=1 stops it
	go run -tags ops ./cmd/dq up $(if $(FLOCI_DOWN),--down)

up: ## start local dependencies (postgres+pgvector, mailpit); FLOCI=1 adds floci, MINIO=1 adds minio (image may not be pullable)
	@test -f deploy/compose/.env || cp deploy/compose/.env.example deploy/compose/.env 2>/dev/null || : > deploy/compose/.env   # .env.example is not committed; every variable has a compose default
	$(COMPOSE) $(if $(FLOCI),--profile floci) $(if $(MINIO),--profile minio) up -d

down: ## stop local dependencies
	$(COMPOSE) --profile floci --profile minio down

cdk-install: ## deploy/cdk: npm ci from the committed lockfile (no AWS call)
	cd deploy/cdk && npm ci --no-audit --no-fund --ignore-scripts

cdk-test: ## deploy/cdk: typecheck and jest (config schema, merge order, synth); offline
	cd deploy/cdk && npx tsc --noEmit && npx jest

cdk-synth: ## deploy/cdk: cdk synth for every environment in config/environments.json (never deploys, no AWS credentials needed)
	cd deploy/cdk && rm -rf cdk.out && AWS_EC2_METADATA_DISABLED=true npx cdk synth -c env=all --quiet

migrate: ## apply migrations
	go run -tags ops ./cmd/dq migrate up

seed: ## deterministic seed (PROFILE=tiny|small|large)
	go run -tags ops ./cmd/dq seed --profile $(or $(PROFILE),tiny)

# Dry run by default; CONFIRM=1 deletes. Selects dangling volumes that Docker itself labels anonymous (never by name shape),
# so a named volume, even one with a 64-hex name, is kept. Never runs `docker volume prune` / `system prune`.
docker-clean-volumes: ## list dangling anonymous Docker volumes; CONFIRM=1 removes them
	@sh tools/ci/docker-clean-volumes.sh

lint-golangci: ## golangci-lint zero-findings gate with a known-bad fixture self-test (pinned version)
	sh tools/ci/golangci.sh
