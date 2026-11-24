.DEFAULT_GOAL := help
COMPOSE := docker compose -f deploy/compose/docker-compose.yml --env-file deploy/compose/.env
FUNCTIONS := lambda worker scheduler
GOFLAGS_ARM := GOOS=linux GOARCH=arm64 CGO_ENABLED=0

.PHONY: help lint lint-lines lint-platform lint-fixtures gen-platform check-gen test test-db build-arm64 gen up down migrate seed

help:
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/ -/'

lint: lint-lines lint-platform ## gofmt, vet, golangci-lint, small-files rule, platform lints (run gen-platform first)
	@test -z "$$(gofmt -l . | grep -v '^internal/gen/')" || (gofmt -l .; exit 1)
	go vet ./...
	golangci-lint run

lint-lines: ## small-files rule (handlers <= 80, others <= 150)
	go run ./tools/lint-lines

# Catalogue directory of the docs repo (private). CI checks it out at the revision in
# .github/docs-revision into .docs-src; locally point it at your docs checkout.
CATALOGS ?= .docs-src/docs/catalogs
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
	$(LINT)/migrationlint -base $(or $(BASE),origin/main)

# Each bad fixture must make its lint fail with exit 1; exit 0 or a tool error (2) fails the target.
lint-fixtures: ## tenantctxlint and cachekeylint must fail on their bad fixtures
	@for l in tenantctxlint cachekeylint; do \
	  $(LINT)/$$l -root tools/lint/$$l/testdata/pos >/dev/null 2>&1; rc=$$?; \
	  if [ $$rc -ne 1 ]; then echo "$$l: bad fixture exited $$rc, want 1"; exit 1; fi; \
	  echo "$$l: bad fixture rejected (exit 1)"; \
	done

test: ## unit tests (race, shuffle)
	go test -race -shuffle=on -short ./...

test-db: ## dbtest suites (docker required; fails instead of skipping)
	DRAQEN_TEST_REQUIRE_DOCKER=1 go test -race -tags dbtest -count=1 -timeout 20m ./...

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
