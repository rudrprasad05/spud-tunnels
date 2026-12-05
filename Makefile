SHELL := /bin/bash
ROOT := $(CURDIR)
BIN_DIR := $(ROOT)/bin
DASHBOARD_DIR := $(ROOT)/web/dashboard
ENV_SCRIPT := $(ROOT)/scripts/load-env.sh
GOOSE := $(BIN_DIR)/goose
export GOCACHE := $(ROOT)/.cache/go-build

.PHONY: help setup doctor dev dev-api dev-web dev-agent dev-control db-up db-down db-logs db-check migrate-up migrate-down migrate-status fmt lint check test build clean

help:
	@printf '%s\n' "make setup        install dependencies and create .env if missing" "make doctor       report safe config and API reachability" "make dev          run API and dashboard with cleanup" "make dev-api      run API" "make dev-web       run dashboard" "make dev-agent     run agent" "make db-up         start PostgreSQL and wait for health" "make db-down       stop PostgreSQL, keep volume" "make db-logs       follow PostgreSQL logs" "make db-check      run SELECT 1 through the Go CLI" "make migrate-up    apply migrations" "make migrate-down  roll back one migration" "make migrate-status show migration status" "make fmt           format Go and frontend" "make lint          run Go and frontend checks" "make check         run static checks" "make test          run Go tests" "make build         build binaries and static dashboard" "make clean         remove generated build output"

setup:
	@bash scripts/setup.sh

doctor:
	@eval "$$($(ENV_SCRIPT))" && go run ./cmd/spudshell doctor

dev:
	@bash scripts/dev.sh

dev-api:
	@eval "$$($(ENV_SCRIPT))" && go run ./cmd/api

dev-web:
	@eval "$$($(ENV_SCRIPT))" && cd "$(DASHBOARD_DIR)" && npm run dev -- --host 127.0.0.1 --port "$${DASHBOARD_PORT:-5173}"

dev-agent:
	@eval "$$($(ENV_SCRIPT))" && go run ./cmd/agent

dev-control:
	@eval "$$($(ENV_SCRIPT))" && go run ./cmd/control

db-up:
	@docker compose up -d postgres
	@bash scripts/wait-for-db.sh

db-down:
	@docker compose down

db-logs:
	@docker compose logs -f postgres

db-check:
	@eval "$$($(ENV_SCRIPT))" && go run ./cmd/spudshell db-check

migrate-up:
	@eval "$$($(ENV_SCRIPT))" && test -n "$${DATABASE_URL:-}" || { echo "DATABASE_URL is required for migrations." >&2; exit 1; }
	@eval "$$($(ENV_SCRIPT))" && "$(GOOSE)" -dir migrations postgres "$${DATABASE_URL}" up

migrate-down:
	@eval "$$($(ENV_SCRIPT))" && test -n "$${DATABASE_URL:-}" || { echo "DATABASE_URL is required for migrations." >&2; exit 1; }
	@eval "$$($(ENV_SCRIPT))" && "$(GOOSE)" -dir migrations postgres "$${DATABASE_URL}" down

migrate-status:
	@eval "$$($(ENV_SCRIPT))" && test -n "$${DATABASE_URL:-}" || { echo "DATABASE_URL is required for migrations." >&2; exit 1; }
	@eval "$$($(ENV_SCRIPT))" && "$(GOOSE)" -dir migrations postgres "$${DATABASE_URL}" status

fmt:
	@gofmt -w ./cmd ./internal
	@cd "$(DASHBOARD_DIR)" && npm run format

lint:
	@go vet ./cmd/... ./internal/...
	@cd "$(DASHBOARD_DIR)" && npm run check

check:
	@go vet ./cmd/... ./internal/...
	@cd "$(DASHBOARD_DIR)" && npm run check

test:
	@go test ./cmd/... ./internal/...

build:
	@mkdir -p "$(BIN_DIR)"
	@go build -buildvcs=false -ldflags "-X main.version=dev" -o "$(BIN_DIR)/api" ./cmd/api
	@go build -buildvcs=false -ldflags "-X main.version=dev" -o "$(BIN_DIR)/agent" ./cmd/agent
	@go build -buildvcs=false -ldflags "-X main.version=dev" -o "$(BIN_DIR)/control" ./cmd/control
	@go build -buildvcs=false -ldflags "-X main.version=dev" -o "$(BIN_DIR)/spudshell" ./cmd/spudshell
	@cd "$(DASHBOARD_DIR)" && npm run build

clean:
	@rm -rf "$(BIN_DIR)" "$(DASHBOARD_DIR)/build" "$(DASHBOARD_DIR)/.svelte-kit"
