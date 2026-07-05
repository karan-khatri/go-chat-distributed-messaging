.PHONY: help build run run-detached stop clean test lint \
        dev-infra dev-infra-stop \
        dev-gateway dev-auth dev-user dev-chat dev-notification dev-presence \
        dev-all \
        logs logs-infra ps \
        migrate-up migrate-down \
        install-tools

# ── Variables ─────────────────────────────────────────────────────────────────
SERVICES := api-gateway auth-service user-service chat-service notification-service presence-service
INFRA    := postgres redis mosquitto

# ── Help ──────────────────────────────────────────────────────────────────────
help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Docker targets (full stack):'
	@awk 'BEGIN {FS = ":.*?## "}  /^(run|stop|clean|logs|ps)[^:]*:.*?## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ''
	@echo 'Local dev targets (hot-reload via air):'
	@awk 'BEGIN {FS = ":.*?## "} /^dev[^:]*:.*?## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ''
	@echo 'Other targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^(build|test|lint|migrate|install)[^:]*:.*?## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# ── Docker (full stack) ───────────────────────────────────────────────────────
run: ## Build images and start all services + infrastructure
	docker compose up --build

run-detached: ## Build images and start everything in background
	docker compose up -d --build

stop: ## Stop all Docker containers
	docker compose down

clean: ## Stop containers, delete volumes, remove build artefacts
	docker compose down -v
	@for svc in $(SERVICES); do rm -rf services/$$svc/tmp services/$$svc/bin; done

logs: ## Tail logs from all Docker containers
	docker compose logs -f

logs-infra: ## Tail logs from infrastructure containers only
	docker compose logs -f $(INFRA)

ps: ## Show status of all Docker containers
	docker compose ps

# ── Local infrastructure (Docker) ─────────────────────────────────────────────
dev-infra: ## Start only infrastructure (Postgres, Redis, Mosquitto) in background
	@echo "Starting infrastructure..."
	docker compose up -d $(INFRA)
	@echo "Infrastructure ready:"
	@echo "  Postgres  → localhost:5432"
	@echo "  Redis     → localhost:6379"
	@echo "  Mosquitto → localhost:1883"

dev-infra-stop: ## Stop infrastructure containers
	docker compose stop $(INFRA)

# ── Local service hot-reload (air) ────────────────────────────────────────────
dev-gateway: ## Run api-gateway locally with hot-reload
	cd services/api-gateway && air

dev-auth: ## Run auth-service locally with hot-reload
	cd services/auth-service && air

dev-user: ## Run user-service locally with hot-reload
	cd services/user-service && air

dev-chat: ## Run chat-service locally with hot-reload
	cd services/chat-service && air

dev-notification: ## Run notification-service locally with hot-reload
	cd services/notification-service && air

dev-presence: ## Run presence-service locally with hot-reload
	cd services/presence-service && air

# ── Run all services locally at once ─────────────────────────────────────────
# Requires: make dev-infra first, then: make dev-all
# Each service log is prefixed with its name and written to services/<svc>/tmp/dev.log
# Press Ctrl-C to stop everything.
dev-all: ## Run all 6 services locally with hot-reload (start dev-infra first)
	@echo "Starting all services locally with hot-reload..."
	@echo "Logs: services/<name>/tmp/dev.log  |  Press Ctrl-C to stop all."
	@trap 'kill 0' INT; \
	for svc in $(SERVICES); do \
		mkdir -p services/$$svc/tmp; \
		( cd services/$$svc && air 2>&1 | sed "s/^/[$$svc] /" ) & \
	done; \
	wait

# ── Build ─────────────────────────────────────────────────────────────────────
build: ## Compile all services to services/<name>/bin/<name>
	@echo "Building all services..."
	@for svc in $(SERVICES); do \
		echo "  Building $$svc..."; \
		mkdir -p services/$$svc/bin; \
		(cd services/$$svc && GOTOOLCHAIN=local go build -o bin/$$svc ./cmd/main.go) || exit 1; \
	done
	@echo "Build complete."

# ── Test & lint ───────────────────────────────────────────────────────────────
test: ## Run tests for all services
	@for svc in $(SERVICES); do \
		echo "Testing $$svc..."; \
		(cd services/$$svc && GOTOOLCHAIN=local go test ./... -v -cover) || exit 1; \
	done

lint: ## Run golangci-lint on all services
	@for svc in $(SERVICES); do \
		echo "Linting $$svc..."; \
		(cd services/$$svc && golangci-lint run ./...) || exit 1; \
	done

# ── Database migrations ───────────────────────────────────────────────────────
migrate-up: ## Run database migrations up
	./scripts/migrate.sh up

migrate-down: ## Run database migrations down
	./scripts/migrate.sh down

# ── Tooling ───────────────────────────────────────────────────────────────────
install-tools: ## Install air (hot-reload) and golangci-lint
	@echo "Installing air..."
	go install github.com/air-verse/air@latest
	@echo "Installing golangci-lint..."
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	@echo "Done. Make sure \$$GOPATH/bin is in your PATH."
