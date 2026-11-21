.DEFAULT_GOAL := help
COMPOSE := docker compose -f deploy/compose/docker-compose.yml --env-file deploy/compose/.env
FUNCTIONS := lambda worker scheduler
GOFLAGS_ARM := GOOS=linux GOARCH=arm64 CGO_ENABLED=0

.PHONY: help lint lint-lines test build-arm64 gen up down migrate seed

help:
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/ -/'

lint: lint-lines ## gofmt, vet, golangci-lint, small-files rule
	@test -z "$$(gofmt -l . | grep -v '^internal/gen/')" || (gofmt -l .; exit 1)
	go vet ./...
	golangci-lint run

lint-lines: ## small-files rule (handlers <= 80, others <= 150)
	go run ./tools/lint-lines

test: ## unit tests (race, shuffle)
	go test -race -shuffle=on -short ./...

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
