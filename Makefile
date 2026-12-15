SHELL := /bin/bash
ROOT := $(CURDIR)
BIN_DIR := $(ROOT)/bin
DASHBOARD_DIR := $(ROOT)/web/dashboard
UI_DIST := $(ROOT)/internal/webui/dist
VERSION ?= dev
LDFLAGS := -X main.version=$(VERSION)
export GOCACHE := $(ROOT)/.cache/go-build

.PHONY: help setup dev dev-web dev-agents ui fmt lint check test test-integration build release-local clean

help:
	@printf '%s\n' "make setup             install dashboard dependencies" "make dev               two local agents (loopback, separate state) plus the dashboard dev server" "make dev-web           dashboard dev server only" "make ui                build the dashboard and embed it in internal/webui/dist" "make fmt / lint / check format, vet + tsc + eslint" "make test              Go unit tests (no root, no Docker)" "make test-integration  root/systemd/Docker/SMART/helper tests (see docs/development.md)" "make build             dashboard + agent, helper and CLI binaries in bin/" "make release-local VERSION=vX.Y.Z  release artifacts in dist/ (unsigned)" "make clean             remove build output"

setup:
	@bash scripts/setup.sh

dev:
	@bash scripts/dev.sh

dev-web:
	@cd "$(DASHBOARD_DIR)" && npm run dev -- --host 127.0.0.1 --port "$${DASHBOARD_PORT:-5173}"

ui:
	@cd "$(DASHBOARD_DIR)" && npm run build
	@find "$(UI_DIST)" -mindepth 1 ! -name .gitkeep -delete
	@cp -r "$(DASHBOARD_DIR)/build/." "$(UI_DIST)/"

fmt:
	@gofmt -w ./cmd ./internal ./phase2
	@cd "$(DASHBOARD_DIR)" && npm run format

lint:
	@go vet ./cmd/... ./internal/... ./phase2/...
	@cd "$(DASHBOARD_DIR)" && npm run check

check: lint

test:
	@go test ./cmd/... ./internal/... ./phase2/...

test-integration:
	@SPUDSHELL_INTEGRATION=1 go test -count=1 -tags integration ./internal/integration/...

build: ui
	@mkdir -p "$(BIN_DIR)"
	@go build -buildvcs=false -tags release -ldflags "$(LDFLAGS)" -o "$(BIN_DIR)/spudshell-agent" ./cmd/spudshell-agent
	@go build -buildvcs=false -ldflags "$(LDFLAGS)" -o "$(BIN_DIR)/spudshell-helper" ./cmd/spudshell-helper
	@go build -buildvcs=false -ldflags "$(LDFLAGS)" -o "$(BIN_DIR)/spudshell" ./cmd/spudshell

# Unsigned release artifacts in dist/ exactly as CI builds them (sign with scripts/release/sign.sh).
release-local: ui
	@bash scripts/release/build.sh "$(if $(filter dev,$(VERSION)),v0.0.0-local,$(VERSION))"

clean:
	@rm -rf "$(BIN_DIR)" "$(DASHBOARD_DIR)/build" "$(ROOT)/dist"
	@find "$(UI_DIST)" -mindepth 1 ! -name .gitkeep -delete
