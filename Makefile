.PHONY: help build run test test-integration test-all test-coverage clean fmt vet lint web-lint swagger dev install-tools env migrate-up migrate-down migrate-status migrate-create db-up db-up-all db-down db-logs web-install web-dev web-build web-env

# --- OS detection ---
ifeq ($(OS),Windows_NT)
  IS_WINDOWS := 1
else
  IS_WINDOWS := 0
endif

# --- Variables ---
BINARY_NAME := server
ifeq ($(IS_WINDOWS),1)
  EXE := .exe
else
  EXE :=
endif

# Single entrypoint: cmd/ta11y (the old cmd/server was removed).
# The frontend lives in web/, not apps/web.
API_DIR := ./apps/api
WEB_DIR := ./web
CMD_PKG := cmd/ta11y
MAIN_PKG := $(API_DIR)/$(CMD_PKG)
BIN_DIR := $(API_DIR)/bin
BINARY_PATH := $(BIN_DIR)/$(BINARY_NAME)$(EXE)
RUN_BINARY := ./bin/$(BINARY_NAME)$(EXE)
# cmd.exe requires backslashes when invoking a relative executable path.
ifeq ($(IS_WINDOWS),1)
  RUN_COMMAND := .\bin\$(BINARY_NAME)$(EXE)
else
  RUN_COMMAND := $(RUN_BINARY)
endif
# golangci-lint has to be built with the same Go toolchain as the code it parses: its
# type-checker is vendored, so a binary built by an older Go panics on newer sources
# ("file requires newer Go version"). `go install` builds against the local toolchain, so
# the copy install-tools produces is preferred over whatever else is on PATH, where a
# package-manager build is easily stale. Falls back to PATH when that copy is absent.
GOLANGCI_VERSION := v2.8.0
GOPATH_BIN := $(subst \,/,$(shell go env GOPATH))/bin
GOLANGCI := $(wildcard $(GOPATH_BIN)/golangci-lint$(EXE))
ifeq ($(GOLANGCI),)
  GOLANGCI := golangci-lint
endif

COVERAGE_FILE := coverage.out
MIGRATION_DIR := $(API_DIR)/migrations/postgres
COMPOSE_FILE := ./deploy/docker/compose.dev.yaml
# Compose command used by the db-* targets. Override for Docker, e.g.:
#   make db-up COMPOSE="docker compose"
COMPOSE ?= podman compose

# Local secrets (the database password, provider keys) live in the git-ignored apps/api/.env,
# seeded by `make env`. Its values become make variables here; only what a recipe needs is
# exported, so the test targets do not inherit them.
-include $(API_DIR)/.env
COMPOSE_ENV := --env-file $(API_DIR)/.env

# --- Helpers (cross-platform commands) ---
ifeq ($(IS_WINDOWS),1)
  # PowerShell helpers
  MKDIR_BIN = powershell -NoProfile -ExecutionPolicy Bypass -Command "New-Item -ItemType Directory -Force '$(BIN_DIR)' | Out-Null"
  RM_BIN    = powershell -NoProfile -ExecutionPolicy Bypass -Command "if (Test-Path '$(BIN_DIR)') { Remove-Item -Recurse -Force '$(BIN_DIR)' }"
  RM_COV    = powershell -NoProfile -ExecutionPolicy Bypass -Command "if (Test-Path '$(COVERAGE_FILE)') { Remove-Item -Force '$(COVERAGE_FILE)' }"
  ENV_COPY  = powershell -NoProfile -ExecutionPolicy Bypass -Command "if (!(Test-Path '.env')) { Write-Host 'Creating .env from config.example.env...'; Copy-Item 'config.example.env' '.env'; Write-Host '.env created. Please update with your local settings.' }"
  WEB_ENV_COPY = powershell -NoProfile -ExecutionPolicy Bypass -Command "if (!(Test-Path '$(WEB_DIR)/.env')) { Write-Host 'Creating web/.env from web/.env.example...'; Copy-Item '$(WEB_DIR)/.env.example' '$(WEB_DIR)/.env'; Write-Host 'web/.env created.' } else { Write-Host 'web/.env already exists; leaving it untouched.' }"
  REQUIRE_NAME = powershell -NoProfile -ExecutionPolicy Bypass -Command "if ([string]::IsNullOrWhiteSpace('$(name)')) { Write-Error 'Error: migration name is required. Usage: make migrate-create name=migration_name'; exit 1 }"
else
  # POSIX helpers
  MKDIR_BIN = mkdir -p $(BIN_DIR)
  RM_BIN    = rm -rf $(BIN_DIR)
  RM_COV    = rm -f $(COVERAGE_FILE)
  ENV_COPY  = sh -c 'if [ ! -f .env ]; then echo "Creating .env from config.example.env..."; cp config.example.env .env; echo ".env created. Please update with your local settings."; fi'
  WEB_ENV_COPY = sh -c 'if [ ! -f $(WEB_DIR)/.env ]; then echo "Creating web/.env from web/.env.example..."; cp $(WEB_DIR)/.env.example $(WEB_DIR)/.env; echo "web/.env created."; else echo "web/.env already exists; leaving it untouched."; fi'
  REQUIRE_NAME = sh -c 'if [ -z "$(name)" ]; then echo "Error: migration name is required. Usage: make migrate-create name=migration_name"; exit 1; fi'
endif

## help: Display this help message
help:
	@echo "Available targets:"
	@echo "  make build            - Build the application binary"
	@echo "  make run              - Build and run the API (reads apps/api/config.yaml)"
	@echo "  make dev              - Run API with hot reload (requires air)"
	@echo "  make db-up            - Start local Postgres for the API using Podman"
	@echo "  make db-up-all        - Start Postgres + Elasticsearch/Kibana/APM (full stack)"
	@echo "  make db-down          - Stop the local container stack"
	@echo "  make db-logs          - Tail Postgres container logs"
	@echo "  make web-install      - Install frontend dependencies (web/)"
	@echo "  make web-dev          - Run the SvelteKit dev server (web/, port 5199)"
	@echo "  make web-build        - Build the frontend for production (web/)"
	@echo "  make web-env          - Create web/.env from web/.env.example if missing"
	@echo "  make test             - Run unit tests (fast, no infra)"
	@echo "  make test-integration - Run integration tests (SQLite + Postgres via Testcontainers; needs Docker)"
	@echo "  make test-all         - Run unit and integration tests"
	@echo "  make test-coverage    - Run tests with coverage report"
	@echo "  make fmt              - Format code with go fmt"
	@echo "  make vet              - Run go vet"
	@echo "  make lint             - Run golangci-lint (requires golangci-lint)"
	@echo "  make web-lint         - Run ESLint for the web app"
	@echo "  make swagger          - Generate Swagger documentation"
	@echo "  make clean            - Remove binary and coverage files"
	@echo "  make env              - Copy config.example.env to .env if not exists"
	@echo "  make install-tools    - Install development tools (swag, goose, air, golangci-lint)"
	@echo "  make migrate-up       - Run database migrations up"
	@echo "  make migrate-down     - Rollback last database migration"
	@echo "  make migrate-status   - Show migration status"
	@echo "  make migrate-create   - Create new migration (usage: make migrate-create name=migration_name)"

## build: Build the application
build:
	@echo "Building $(BINARY_NAME)..."
	@$(MKDIR_BIN)
	@go build -o $(BINARY_PATH) $(MAIN_PKG)
	@echo "Build complete: $(BINARY_PATH)"

## run: Build and run the application
run: export DATABASE_URL := $(DATABASE_URL)
run: build
	@echo "Running $(BINARY_NAME)..."
	@cd $(API_DIR) && $(RUN_COMMAND)

## dev: Run with hot reload using air
dev: export DATABASE_URL := $(DATABASE_URL)
dev: env
	@echo "Starting development server with hot reload..."
	@cd $(API_DIR) && air --build.cmd "go build -o $(RUN_BINARY) ./$(CMD_PKG)" --build.bin "$(RUN_BINARY)"

## test: Run unit tests (fast, no infra; integration tests are excluded by build tag)
test:
	@echo "Running unit tests..."
	@go test -v $(API_DIR)/...

## test-integration: Run integration tests (SQLite + Postgres via Testcontainers; needs Docker)
test-integration:
	@echo "Running integration tests..."
	@go test -v -tags=integration $(API_DIR)/...

## test-all: Run unit and integration tests
test-all: test test-integration

## test-coverage: Run tests with coverage
test-coverage:
	@echo "Running tests with coverage..."
	@go test -v -race -coverprofile=$(COVERAGE_FILE) -covermode=atomic $(API_DIR)/...
	@echo "Coverage report:"
	@go tool cover -func=$(COVERAGE_FILE)
	@echo ""
	@echo "To view HTML coverage report, run: go tool cover -html=$(COVERAGE_FILE)"

## fmt: Format code
fmt:
	@echo "Formatting code..."
	@cd $(API_DIR) && go fmt ./...

## vet: Run go vet
vet:
	@echo "Running go vet..."
	@cd $(API_DIR) && go vet ./...

## lint: Run golangci-lint
lint: fmt vet
	@echo "Running golangci-lint..."
	@cd $(API_DIR) && $(GOLANGCI) run ./...

## web-lint: Run web linting with ESLint
web-lint:
	@echo "Running web lint..."
	@cd $(WEB_DIR) && npm run lint

## swagger: Generate Swagger documentation
swagger:
	@echo "Generating Swagger documentation..."
	@cd $(API_DIR) && swag init -g $(CMD_PKG)/main.go -o docs
	@echo "Swagger docs generated in $(API_DIR)/docs"

## clean: Remove binary and coverage files
clean:
	@echo "Cleaning..."
	@$(RM_BIN)
	@$(RM_COV)
	@echo "Clean complete"

## env: Create .env from example if it doesn't exist
env:
	@cd $(API_DIR) && $(ENV_COPY)

## db-up: Start local Postgres (Podman by default) for the API
db-up: env
	@echo "Starting Postgres ($(COMPOSE))..."
	@$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) up -d postgres
	@echo "Postgres is up on localhost:5432. The API auto-creates the database and runs migrations on start."

## db-up-all: Start Postgres plus the observability stack (Elasticsearch/Kibana/APM)
db-up-all: env
	@echo "Starting full local stack (Postgres + Elasticsearch + Kibana + APM)..."
	@$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) up -d

## db-down: Stop the local container stack
db-down:
	@echo "Stopping local container stack..."
	@$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) down

## db-logs: Tail Postgres container logs
db-logs:
	@$(COMPOSE) -f $(COMPOSE_FILE) $(COMPOSE_ENV) logs -f postgres

## web-install: Install frontend dependencies
web-install:
	@echo "Installing frontend dependencies..."
	@cd $(WEB_DIR) && npm install

## web-env: Create web/.env from web/.env.example if it doesn't exist
web-env:
	@$(WEB_ENV_COPY)

## web-dev: Run the SvelteKit dev server (port 5199)
web-dev: web-env
	@echo "Starting SvelteKit dev server on http://localhost:5199 ..."
	@cd $(WEB_DIR) && npm run dev -- --port 5199 --strictPort

## web-build: Build the frontend for production
web-build:
	@echo "Building frontend..."
	@cd $(WEB_DIR) && npm run build

## install-tools: Install required development tools
install-tools:
	@echo "Installing development tools..."
	@echo "Installing swag..."
	@go install github.com/swaggo/swag/cmd/swag@latest
	@echo "Installing goose..."
	@go install github.com/pressly/goose/v3/cmd/goose@latest
	@echo "Installing air (hot reload)..."
	@go install github.com/air-verse/air@latest
	@echo "Installing golangci-lint..."
	@echo "  (pinned: the linter's findings are part of the build contract, and the v2 module"
	@echo "   path differs from v1 -- @latest on the old path silently installs v1.64.8)"
	@go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	@echo "All tools installed!"

## migrate-up: Run migrations up
migrate-up:
	@echo "Running migrations..."
	@goose -dir $(MIGRATION_DIR) postgres "$(DATABASE_URL)" up

## migrate-down: Rollback last migration
migrate-down:
	@echo "Rolling back last migration..."
	@goose -dir $(MIGRATION_DIR) postgres "$(DATABASE_URL)" down

## migrate-status: Show migration status
migrate-status:
	@echo "Migration status:"
	@goose -dir $(MIGRATION_DIR) postgres "$(DATABASE_URL)" status

## migrate-create: Create new migration (usage: make migrate-create name=migration_name)
migrate-create:
	@$(REQUIRE_NAME)
	@echo "Creating migration: $(name)"
	@goose -dir $(MIGRATION_DIR) create $(name) sql
	@echo "Migration created in $(MIGRATION_DIR)"
