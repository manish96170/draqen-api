.DEFAULT_GOAL := help
COMPOSE := docker compose -f deploy/compose/docker-compose.yml --env-file deploy/compose/.env
FUNCTIONS := lambda worker scheduler
GOFLAGS_ARM := GOOS=linux GOARCH=arm64 CGO_ENABLED=0

.PHONY: help lint lint-lines lint-platform lint-fixtures catalog-sync catalog-check gen-platform check-gen test test-db build-arm64 gen up down migrate seed docker-clean-volumes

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

gen-platform: ## generate eventcat, permcat, registries, routes (CATALOGS=<docs>/docs/catalogs)
	go run ./tools/gen/eventcat -catalog $(CATALOGS)
	go run ./tools/gen/permcat -catalog $(CATALOGS)
	go run ./tools/gen/registries -catalog $(CATALOGS)
	go run ./tools/gen/routes

check-gen: ## generated files are present and current (run gen-platform first)
	go run ./tools/gen/eventcat -catalog $(CATALOGS) -check
	go run ./tools/gen/permcat -catalog $(CATALOGS) -check
	go run ./tools/gen/registries -catalog $(CATALOGS) -check
	go run ./tools/gen/routes -check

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
	$(LINT)/migrationlint -base $(or $(BASE),origin/main)

# Compiled lints must exit 1 with the expected rule on the bad fixtures and 0 on the clean ones; build or tool errors fail.
lint-fixtures: ## tenantctxlint and cachekeylint must fail on their bad fixtures
	tools/ci/lint-fixtures.sh

test: ## unit tests (race, shuffle)
	go test -race -shuffle=on -short ./...

catalog-sync: ## refresh catalogs-snapshot from a docs checkout (DOCS=<docs repo checkout>)
	go run ./tools/catsnap sync -docs "$(DOCS)"

catalog-check: ## manifest and files of catalogs-snapshot agree (does not contact the docs repo)
	go run ./tools/catsnap check

test-db: ## dbtest and eventcat suites (docker required; fails instead of skipping)
	DRAQEN_CATALOGS=$(abspath $(CATALOGS)) DRAQEN_TEST_REQUIRE_DOCKER=1 go test -race -tags 'dbtest,eventcat' -count=1 -p 2 -timeout 20m ./...

build-arm64: ## Lambda zips for provided.al2023 arm64 into bin/
	@mkdir -p bin
	@for f in $(FUNCTIONS); do \
	  $(GOFLAGS_ARM) go build -trimpath -ldflags="-s -w" -o bin/$$f/bootstrap ./cmd/$$f && \
	  (cd bin/$$f && zip -q -j ../$$f.zip bootstrap); \
	done

gen: ## codegen (routes, catalogs, sqlc, SDKs); placeholder until dq lands
	go run ./cmd/dq gen

up: ## start local dependencies (postgres+pgvector, minio, mailpit); FLOCI=1 adds floci
	@test -f deploy/compose/.env || cp deploy/compose/.env.example deploy/compose/.env
	$(COMPOSE) $(if $(FLOCI),--profile floci) up -d

down: ## stop local dependencies
	$(COMPOSE) --profile floci down

migrate: ## apply migrations
	go run ./cmd/dq migrate up

seed: ## deterministic seed (PROFILE=tiny|small|large)
	go run ./cmd/dq seed --profile $(or $(PROFILE),tiny)

# Removes ONLY dangling anonymous volumes (64-hex names, attached to no container). It never touches containers or named volumes,
# and never runs `docker volume prune` / `system prune`. Safe to run any time; prints the counts.
docker-clean-volumes: ## remove dangling anonymous Docker volumes (leftovers of old test runs) and print counts
	@before=$$(docker volume ls -q | wc -l | tr -d ' '); \
	ids=$$(docker volume ls -q -f dangling=true | grep -E '^[0-9a-f]{64}$$' || true); \
	n=$$(printf '%s' "$$ids" | grep -c . || true); \
	if [ "$$n" -gt 0 ]; then printf '%s\n' "$$ids" | xargs docker volume rm >/dev/null 2>&1 || true; fi; \
	after=$$(docker volume ls -q | wc -l | tr -d ' '); \
	echo "volumes before=$$before dangling-anonymous=$$n after=$$after"
