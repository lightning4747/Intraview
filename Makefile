SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

GO ?= go
GOPATH_BIN := $(shell $(GO) env GOPATH)/bin
SQLC ?= $(shell command -v sqlc 2>/dev/null || echo $(GOPATH_BIN)/sqlc)
GOOSE ?= $(shell command -v goose 2>/dev/null || echo $(GOPATH_BIN)/goose)
PYTHON ?= $(CURDIR)/apps/worker/.venv/bin/python
PYTEST ?= $(CURDIR)/apps/worker/.venv/bin/pytest
RUFF ?= $(CURDIR)/apps/worker/.venv/bin/ruff
IMPORT_LINTER ?= $(CURDIR)/apps/worker/.venv/bin/lint-imports
SEMGREP ?= $(shell command -v semgrep 2>/dev/null || echo $(CURDIR)/.semgrep-venv/bin/semgrep)
NPM ?= npm
K6 ?= k6
DOCKER ?= docker

API_DIR := apps/api
WORKER_DIR := apps/worker
WEB_DIR := apps/web
COMPOSE_TEST_FILE := deploy/docker-compose.test.yml

export PATH := $(GOPATH_BIN):$(PATH)

.PHONY: help setup lint format format-check typecheck test test-unit test-api test-worker test-web \
	test-integration test-contract test-concurrency test-race test-fuzz test-coverage \
	test-migrations test-failure check-generated check-architecture security security-rules-test \
	build verify-fast verify verify-full load-smoke load-test test-env-up test-env-down clean

help: ## Show available targets and verification levels
	@awk 'BEGIN {FS = ":.*## "; printf "\nIntraview Verification & Development Targets\n\n"} /^[a-zA-Z0-9_-]+:.*?## / { printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

setup: ## Install local dev tooling (Go tools, worker venv, web deps)
	$(GO) install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.27.0
	$(GO) install github.com/pressly/goose/v3/cmd/goose@v3.24.0
	cd $(WORKER_DIR) && python3.11 -m venv .venv && .venv/bin/pip install -r requirements-dev.txt
	cd $(WEB_DIR) && $(NPM) ci

lint: ## Run linters across Go, Python, and TypeScript
	cd $(API_DIR) && $(GO) vet ./...
	cd $(WORKER_DIR) && $(RUFF) check .
	cd $(WEB_DIR) && $(NPM) run lint

format: ## Format Go, Python, and check formatting
	cd $(API_DIR) && gofmt -w .
	cd $(WORKER_DIR) && $(RUFF) format .

format-check: ## Fail if Go or Python files are unformatted
	@unformatted=$$(cd $(API_DIR) && gofmt -l .); if [ -n "$$unformatted" ]; then echo "Unformatted Go files:"; echo "$$unformatted"; exit 1; fi
	cd $(WORKER_DIR) && $(RUFF) format --check .

typecheck: ## Run strict TypeScript typecheck
	cd $(WEB_DIR) && $(NPM) run typecheck

test: test-unit ## Alias for fast unit tests across all services

test-unit: ## Run fast unit tests (no Docker required)
	cd $(API_DIR) && $(GO) test -count=1 $$($(GO) list ./... | grep -v internal/infrastructure/postgres$$)
	cd $(WORKER_DIR) && $(PYTEST) -q
	cd $(WEB_DIR) && $(NPM) test

test-api: ## Run Go API unit tests with race detector (excluding Testcontainers postgres)
	cd $(API_DIR) && $(GO) test -race -count=1 $$($(GO) list ./... | grep -v internal/infrastructure/postgres$$)

test-worker: ## Run Python worker pytest suite
	cd $(WORKER_DIR) && $(PYTEST) -v

test-web: ## Run frontend Vitest/Node test suite
	cd $(WEB_DIR) && $(NPM) test

test-integration: ## Run Testcontainers Postgres integration tests (requires Docker)
	cd $(API_DIR) && $(GO) test -race -count=1 -v ./internal/infrastructure/postgres/...

test-contract: ## Run cross-language HMAC contract & OpenAPI determinism tests
	cd $(API_DIR) && $(GO) test -race -count=1 -run 'TestHMAC|TestGenerateOpenAPI' ./internal/infrastructure/security/... ./internal/interfaces/http/...
	cd $(WORKER_DIR) && $(PYTEST) -v tests/test_hmac_vectors.py tests/test_hmac_auth.py

test-concurrency: ## Run Testcontainers 20-goroutine concurrency tests (requires Docker)
	cd $(API_DIR) && $(GO) test -race -count=1 -v -run 'TestConcurrency' ./internal/infrastructure/postgres/...

test-race: ## Run full Go test suite with -race (requires Docker for postgres)
	cd $(API_DIR) && $(GO) test -race -count=1 ./...

test-fuzz: ## Run bounded Go fuzz tests (10s per target)
	cd $(API_DIR) && $(GO) test -fuzz=FuzzVerifyRequest -fuzztime=10s ./internal/infrastructure/security
	cd $(API_DIR) && $(GO) test -fuzz=FuzzNormalizeEmail -fuzztime=10s ./internal/domain
	cd $(API_DIR) && $(GO) test -fuzz=FuzzParseAndValidateLLMJSON -fuzztime=10s ./internal/infrastructure/llm

test-coverage: ## Generate coverage reports for Go API and Python worker
	cd $(API_DIR) && $(GO) test -coverprofile=coverage.out $$($(GO) list ./... | grep -v internal/infrastructure/postgres$$) && $(GO) tool cover -func=coverage.out | tail -n 15
	cd $(WORKER_DIR) && $(PYTEST) --cov=app --cov-report=term-missing

test-migrations: ## Verify sqlc vet and Goose up/down/up migrations against Testcontainers Postgres
	cd $(API_DIR) && $(SQLC) vet && $(GO) test -race -count=1 -v -run 'TestMigrations|TestSoftDelete' ./internal/infrastructure/postgres/...

test-failure: ## Run Testcontainers failure-injection tests (requires Docker)
	cd $(API_DIR) && $(GO) test -race -count=1 -v -run 'TestFailureInjection' ./internal/infrastructure/postgres/...

check-generated: ## Verify sqlc generated code and OpenAPI schema are up to date
	cd $(API_DIR) && $(SQLC) vet && $(SQLC) generate
	cd $(API_DIR) && $(GO) run ./cmd/openapi > /tmp/intraview-openapi.json
	@diff -u apps/api/openapi.json /tmp/intraview-openapi.json || (echo "Run 'make gen-openapi' to update apps/api/openapi.json"; exit 1)
	git diff --exit-code -- $(API_DIR)/internal/infrastructure/postgres/gen $(API_DIR)/openapi.json

gen-openapi: ## Export OpenAPI 3.1 spec from Go Huma router
	cd $(API_DIR) && $(GO) run ./cmd/openapi > openapi.json
	cd $(WEB_DIR) && npx openapi-typescript ../api/openapi.json -o src/api/schema.d.ts

check-architecture: ## Run Go, Python, and TypeScript architecture fitness checks
	cd $(API_DIR) && $(GO) test -count=1 -v -run 'TestArchitecture' ./internal/...
	@if [ -x "$(IMPORT_LINTER)" ]; then cd $(WORKER_DIR) && $(IMPORT_LINTER); else echo "import-linter not installed in $(WORKER_DIR)/.venv; skipping"; exit 1; fi
	@if [ -x "$(WEB_DIR)/node_modules/.bin/depcruise" ]; then cd $(WEB_DIR) && npx depcruise --config .dependency-cruiser.cjs src functions; else echo "dependency-cruiser not installed in $(WEB_DIR); skipping"; exit 1; fi

security-rules-test: ## Verify custom Semgrep rules against positive/negative fixtures
	@if [ -x "$(SEMGREP)" ]; then HOME=/tmp SEMGREP_SETTINGS_FILE=/tmp/semgrep-settings.yml SEMGREP_VERSION_CACHE_PATH=/tmp/semgrep-version $(SEMGREP) --disable-version-check --metrics=off --test tests/semgrep/; else echo "semgrep not installed"; exit 1; fi

security: ## Run Semgrep SAST rules against apps/
	@if [ -x "$(SEMGREP)" ]; then HOME=/tmp SEMGREP_SETTINGS_FILE=/tmp/semgrep-settings.yml SEMGREP_VERSION_CACHE_PATH=/tmp/semgrep-version $(SEMGREP) --disable-version-check --metrics=off --config tests/semgrep/rules.yml --error apps/; else echo "semgrep not installed"; exit 1; fi

build: ## Build Go API binary and frontend production bundle
	cd $(API_DIR) && $(GO) build -o bin/server ./cmd/server
	cd $(WEB_DIR) && $(NPM) run build

verify-fast: lint typecheck test-unit check-architecture security ## Fast pre-edit/post-edit verification (no Docker)

verify: verify-fast test-integration test-contract test-migrations check-generated build ## Full required pre-merge verification

verify-full: verify test-fuzz test-failure ## Extended verification (concurrency repeats, fuzzing, failure injection)
	cd $(API_DIR) && $(GO) test -race -count=5 -run 'TestConcurrency' ./internal/infrastructure/postgres/...

test-env-up: ## Start isolated Docker Compose load/e2e test environment with fake providers
	$(DOCKER) compose -f $(COMPOSE_TEST_FILE) up -d --build

test-env-down: ## Tear down isolated Docker Compose test environment
	$(DOCKER) compose -f $(COMPOSE_TEST_FILE) down -v

load-smoke: ## Run k6 smoke test against local isolated test env (requires ALLOW_LOAD_TEST=1)
	ALLOW_LOAD_TEST=1 BASE_URL=http://127.0.0.1:18080 $(K6) run tests/load/smoke.js

load-test: ## Run k6 contention & auth stress tests against local isolated test env
	ALLOW_LOAD_TEST=1 BASE_URL=http://127.0.0.1:18080 $(K6) run tests/load/contention.js
	ALLOW_LOAD_TEST=1 BASE_URL=http://127.0.0.1:18080 $(K6) run tests/load/auth_stress.js

clean: ## Remove generated test artifacts and build binaries
	rm -f $(API_DIR)/coverage.out $(API_DIR)/bin/server /tmp/intraview-openapi.json
