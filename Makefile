# ═══════════════════════════════════════════════════════════════════════════════
# iAssist LMS — Makefile
# ═══════════════════════════════════════════════════════════════════════════════

APP_NAME    := iassist-lms
CMD_PATH    := ./cmd/server
BUILD_DIR   := ./bin
BINARY      := $(BUILD_DIR)/$(APP_NAME)
MIGRATIONS  := ./migrations

.DEFAULT_GOAL := help

# ─── Help ─────────────────────────────────────────────────────────────────────
.PHONY: help
help:
	@echo ""
	@echo "  iAssist LMS — Available targets"
	@echo "  ────────────────────────────────────────────────────────────────────"
	@echo "  make dev            Start dev server with live reload (air)"
	@echo "  make run            Build and run the server"
	@echo "  make build          Compile binary to $(BINARY)"
	@echo "  make test           Run all tests"
	@echo "  make test-cover     Run tests with coverage report"
	@echo "  make lint           Run golangci-lint"
	@echo "  make fmt            Format all Go code"
	@echo "  make tidy           Tidy go.mod and go.sum"
	@echo "  make docker-up      Start Docker services (Postgres + Redis)"
	@echo "  make docker-down    Stop Docker services"
	@echo "  make migrate-up     Apply pending migrations"
	@echo "  make migrate-down   Rollback last migration"
	@echo "  make migrate-status Show migration status"
	@echo "  make migrate-create NAME=<name> Create a new migration"
	@echo "  make sqlc-gen       Run sqlc code generation"
	@echo "  make seed           Seed the database with sample data"
	@echo "  make clean          Remove build artifacts"
	@echo ""

# ─── Development ──────────────────────────────────────────────────────────────
.PHONY: dev
dev:
	@which air > /dev/null || go install github.com/air-verse/air@latest
	air -c .air.toml

.PHONY: run
run: build
	$(BINARY)

.PHONY: build
build:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="-w -s" -o $(BINARY) $(CMD_PATH)
	@echo "Built: $(BINARY)"

# ─── Testing ──────────────────────────────────────────────────────────────────
.PHONY: test
test:
	go test ./... -v -race

.PHONY: test-cover
test-cover:
	go test ./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# ─── Code Quality ─────────────────────────────────────────────────────────────
.PHONY: lint
lint:
	@which golangci-lint > /dev/null || go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	golangci-lint run ./...

.PHONY: fmt
fmt:
	gofmt -w .
	goimports -w .

.PHONY: tidy
tidy:
	go mod tidy

# ─── Docker ───────────────────────────────────────────────────────────────────
.PHONY: docker-up
docker-up:
	docker compose up -d postgres redis
	@echo "Waiting for PostgreSQL to be ready..."
	@sleep 3
	@echo "Services started."

.PHONY: docker-down
docker-down:
	docker compose down

.PHONY: docker-all
docker-all:
	docker compose up --build

# ─── Migrations ───────────────────────────────────────────────────────────────
.PHONY: migrate-up
migrate-up:
	goose -dir $(MIGRATIONS) postgres "$(shell cat .env | grep DB_ | sed 's/DB_HOST=//;s/DB_PORT=//;s/DB_USER=//;s/DB_PASSWORD=//;s/DB_NAME=//' | tr '\n' ' ')" up

.PHONY: migrate-up-env
migrate-up-env:
	@DB_DSN="postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=$(DB_SSLMODE)"; \
	goose -dir $(MIGRATIONS) postgres "$$DB_DSN" up

.PHONY: migrate-down
migrate-down:
	goose -dir $(MIGRATIONS) postgres "$$DB_DSN" down

.PHONY: migrate-status
migrate-status:
	goose -dir $(MIGRATIONS) postgres "$$DB_DSN" status

.PHONY: migrate-create
migrate-create:
	@test -n "$(NAME)" || (echo "Usage: make migrate-create NAME=<migration_name>"; exit 1)
	goose -dir $(MIGRATIONS) create $(NAME) sql

# ─── SQLC ─────────────────────────────────────────────────────────────────────
.PHONY: sqlc-gen
sqlc-gen:
	@which sqlc > /dev/null || go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
	sqlc generate

# ─── Database Seeding ─────────────────────────────────────────────────────────
.PHONY: seed
seed: build
	$(BINARY) -seed

# ─── Cleanup ──────────────────────────────────────────────────────────────────
.PHONY: clean
clean:
	rm -rf $(BUILD_DIR) coverage.out coverage.html

# ─── Install dev tools ────────────────────────────────────────────────────────
.PHONY: install-tools
install-tools:
	go install github.com/air-verse/air@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
	go install github.com/pressly/goose/v3/cmd/goose@latest
	go install golang.org/x/tools/cmd/goimports@latest
	@echo "All dev tools installed."
