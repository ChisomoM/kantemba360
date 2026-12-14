# Backend without Docker. Copy .env.example to .env first; these targets load it.
.PHONY: help run-api run-worker migrate migrate-down migrate-status build test lint new-module

ENV = set -a; [ -f .env ] && . ./.env; set +a;
TEST_DATABASE_URL ?= postgres://postgres:postgres@localhost:5432/kantemba360_test?sslmode=disable

help:
	@echo "make run-api         Run the API"
	@echo "make run-worker      Run the job worker"
	@echo "make migrate         Apply migrations (also: migrate-down, migrate-status)"
	@echo "make build           Build bin/api, bin/worker and bin/migrate"
	@echo "make test            go vet and go test (integration tests use TEST_DATABASE_URL)"
	@echo "make lint            gofmt and go vet"
	@echo "make new-module NAME=catalog   Copy the module template"

run-api:
	$(ENV) go run ./cmd/api

run-worker:
	$(ENV) go run ./cmd/worker

migrate:
	$(ENV) go run ./cmd/migrate up

migrate-down:
	$(ENV) go run ./cmd/migrate down

migrate-status:
	$(ENV) go run ./cmd/migrate status

build:
	go build -o bin/ ./cmd/...

test:
	go vet ./...
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./...

lint:
	gofmt -l -w .
	go vet ./...

new-module:
	@if [ -z "$(NAME)" ]; then \
		echo "Usage: make new-module NAME=modulename"; \
		exit 1; \
	fi
	@mkdir -p modules/$(NAME)
	@cp -r modules/_template/* modules/$(NAME)/
	@find modules/$(NAME)/ -type f -exec sed -i 's/MODULENAME/$(NAME)/g' {} +
	@echo "Created modules/$(NAME)/. Next steps:"
	@echo "  1. Add a migration in db/migrations/ for the module's tables"
	@echo "  2. In internal/wiring/wiring.go, add $(NAME).Permissions to ModulePermissions"
	@echo "  3. In internal/wiring/router.go, call $(NAME).RegisterRoutes"
	@echo "  4. Add your own fields in modules/$(NAME)/models.go"
