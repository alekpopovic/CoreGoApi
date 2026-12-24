SHELL := /bin/sh
GO_BIN := $(shell mise which go 2>/dev/null || command -v go)
export PATH := $(CURDIR)/tmp/tools:$(dir $(GO_BIN)):$(PATH)
unexport GOROOT
export GO_API_HOME ?= $(CURDIR)
export GO_API_DB_DSN ?= postgres://postgres:postgres@127.0.0.1:5433/go_api?sslmode=disable

.PHONY: help setup dev up down restart logs check test build run/api db/psql db/migrations/new db/migrations/up migrate-new dbuild
help:
	@sed -n 's/^## //p' Makefile

## setup - download dependencies and create local configuration
setup:
	@test -f .env || cp .env.example .env
	go mod download
	docker compose config -q

## dev / up - start local services with hot reload
dev up:
	docker compose up -d --build --wait

## down - stop services and retain the database volume
down:
	docker compose down

## restart - restart the API
restart:
	docker compose restart api

## logs - stream local service logs
logs:
	docker compose logs -f

## run/api - run the Go server on the host
run/api:
	go run ./cmd/api

## db/psql - open a shell inside the local database
db/psql:
	docker compose exec postgres psql -U postgres -d go_api

## migrate-new name=... - create paired migration files with the migrate CLI
migrate-new db/migrations/new:
	@test -n "$(name)"
	go run github.com/golang-migrate/migrate/v4/cmd/migrate@v4.17.1 create -seq -ext sql -dir migrations "$(name)"

.PHONY: migrate-up migrate-down
## migrate-up - apply pending migrations
migrate-up db/migrations/up:
	go run ./cmd/migrate up

## migrate-down - roll back one migration
migrate-down:
	go run ./cmd/migrate down

## check - verify dependencies, formatting, vet, tests and build
check:
	@.codex/check.sh

## test - run tests with the race detector
test:
	go test -race ./...

## build - compile the API for the current host
build:
	go build -trimpath -o bin/api ./cmd/api

## docker-build - build the production image
.PHONY: docker-build
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
dbuild docker-build:
	docker build --build-arg VERSION="$(VERSION)" -t coregoapi:local .

.PHONY: test-integration coverage tools lint vuln bench fuzz
## test-integration - run race tests and migration checks on disposable PostgreSQL 16
test-integration:
	scripts/integration.sh

## coverage - generate tmp/coverage.out and HTML with integration coverage
coverage:
	scripts/integration.sh -coverpkg=./internal/... -coverprofile=tmp/coverage.out
	go tool cover -html=tmp/coverage.out -o tmp/coverage.html
	go tool cover -func=tmp/coverage.out | tail -1
	@grep -E '^mode:|/internal/(auth|data|movies|users|validator)/' tmp/coverage.out >tmp/domain.out
	@printf 'Domain packages '
	@go tool cover -func=tmp/domain.out | tail -1

## tools - install pinned checkers into tmp/tools
tools:
	GOBIN=$(CURDIR)/tmp/tools go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
	GOBIN=$(CURDIR)/tmp/tools go install golang.org/x/vuln/cmd/govulncheck@v1.11.0

## lint / vuln - check source and dependencies
lint:
	golangci-lint run ./...
vuln:
	govulncheck ./...
bench:
	go test -run '^$$' -bench=. -benchmem ./internal/...
fuzz:
	go test ./internal/server -fuzz=FuzzReadJSON -fuzztime=5s
	go test ./internal/validator -fuzz=FuzzEmail -fuzztime=5s

.PHONY: smoke
## smoke - verify an existing image with isolated PostgreSQL and Mailpit
smoke:
	scripts/smoke.sh

.PHONY: client
client:
	mkdir -p tmp/client
	npx --yes openapi-typescript@7.10.1 docs/openapi.yaml -o tmp/client/schema.ts
	cp docs/client.ts tmp/client/

.PHONY: vendor audit api
## vendor - refresh module files and vendored dependencies
vendor:
	go mod tidy
	go mod verify
	go mod vendor

## audit - run project checks, static analysis and race tests
audit: check lint vuln test

## api - start the local API with its dependencies
api:
	docker compose up --build api

.PHONY: load
PROFILE ?= smoke
load:
	docker run --rm --network host -i -e PROFILE=$(PROFILE) -e ACCESS_TOKEN grafana/k6:1.0.0 run - < tests/load/api.js

## module - generate an account-owned CRUD module with name=products
.PHONY: module
module: export MODULE_NAME = $(name)
module:
	go run ./cmd/generator "$$MODULE_NAME"

## test-module - check generated CRUD routes in a disposable repository and database
.PHONY: test-module
test-module:
	scripts/test-module.sh

## load-local - compare movie queries on 100k disposable rows
.PHONY: load-local
load-local:
	COREGO_LOAD=1 scripts/integration.sh -run '^TestMovieLoad$$' -bench '^BenchmarkMoviePage$$' -benchtime=10x -v

.PHONY: coverage-ci coverage-target
## coverage-ci - enforce current coverage floors with integration tests
coverage-ci: coverage
	scripts/coverage.sh 65 73 74
## coverage-target - check release goals for total, domain and auth/billing coverage
coverage-target: coverage-full
	scripts/coverage.sh 90 90 95

.PHONY: sdk
## sdk - generate and validate Go, Python, JavaScript, Postman and static API documentation
sdk: client
	scripts/sdk.sh

.PHONY: browser
## browser - exercise the admin dashboard and passkey login in temporary containers and Chromium
browser: docker-build
	tests/browser/check.sh

## load-million - verify page and cursor queries with one million movies
.PHONY: load-million
load-million:
	COREGO_MILLION=1 $(MAKE) load-local

## identity-test - link and sign in via local OAuth PKCE and signed SAML assertions
.PHONY: identity-test
identity-test:
	scripts/identity.sh
	npm install --prefix tmp/browser --ignore-scripts --no-audit --no-fund playwright-core@1.66.1
	node tmp/browser/node_modules/playwright-core/cli.js install --only-shell chromium
	COREGO_IDENTITY_TEST=1 NODE_PATH="$(CURDIR)/tmp/browser/node_modules" scripts/integration.sh -run '^TestLocalIdentity$$' -v

.PHONY: dev-full stop-dev seed reset-dev doctor paddle-test
## dev-full - run the isolated development stack with cache, object storage and identity
dev-full:
	scripts/dev.sh up
## stop-dev - stop the development stack and retain its volumes
stop-dev:
	scripts/dev.sh stop
## seed - create development accounts and a demo organization
seed:
	scripts/dev.sh seed
## reset-dev - remove corego-dev volumes with CONFIRM_RESET=corego-dev
reset-dev:
	scripts/dev.sh reset
## doctor - validate the toolchain, Compose and API configuration
doctor:
	scripts/dev.sh doctor
## paddle-test - exercise checkout, trial, recovery and refunds against local fixtures
paddle-test:
	scripts/integration.sh -run 'Test(Paddle|TeamTrial|GraceAndTrial|CanceledCheckout|RecoverRefund|CouponControls|OperationsReports|ReadBreaker|RejectedProviderResponses|Provider|Reconcile)' -v

.PHONY: test-all coverage-full
## coverage-full - instrument the API with real OAuth, SAML, WebAuthn, Redis and MinIO tests
coverage-full:
	scripts/full-test.sh
## test-all - run checks, full integration coverage, browser, release and load tests
test-all:
	$(MAKE) doctor check verify-migrations
	@test -x tmp/tools/golangci-lint && test -x tmp/tools/govulncheck || $(MAKE) tools
	$(MAKE) lint vuln
	.codex/check.sh -race
	$(MAKE) coverage-target
	$(MAKE) sdk-test
	$(MAKE) docker-build
	$(MAKE) smoke
	tests/browser/check.sh
	$(MAKE) load-million load-users
	scripts/replicas.sh
	if [ "$(SKIP_SOAK)" != "1" ]; then ISOLATED_LOAD=soak $(MAKE) smoke; fi

.PHONY: paddle-tunnel
## paddle-tunnel - test signed Paddle simulations on an isolated ngrok receiver
paddle-tunnel:
	scripts/paddle-tunnel.sh

.PHONY: load-accounts
## load-accounts - exercise registration, login, team and subscription reads on two isolated replicas
load-accounts: docker-build
	scripts/replicas.sh

.PHONY: demo
## demo - seed the isolated dev stack with plans, teams and fixtures (DEMO_ROWS=100)
demo:
	scripts/dev.sh demo

.PHONY: sdk-test
## sdk-test - execute four generated subscription clients against a loopback contract fixture
sdk-test: sdk
	tests/sdk/check.sh

.PHONY: paddle-checkout
## paddle-checkout - complete a one-seat Sandbox trial in Chromium while paddle-tunnel runs
paddle-checkout:
	npm install --prefix tmp/browser --ignore-scripts --no-audit --no-fund playwright-core@1.66.1
	node tmp/browser/node_modules/playwright-core/cli.js install --only-shell chromium
	NODE_PATH="$(CURDIR)/tmp/browser/node_modules" node tests/browser/checkout.js

.PHONY: load-users
## load-users - exercise one million accounts and 250,000 subscriptions on disposable PostgreSQL 16
load-users:
	COREGO_ACCOUNT_SCALE=isolated scripts/integration.sh -run '^TestAccountScale$$' -v

.PHONY: verify-migrations
## verify-migrations - check migration pairing and data compatibility from schema version 56
verify-migrations:
	scripts/verify-migrations.sh
