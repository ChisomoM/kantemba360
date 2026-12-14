# KaNtemba360. Run these from the repo root.
.PHONY: help dev down logs migrate migrate-down migrate-status test test-backend test-frontend build

TEST_DATABASE_URL ?= postgres://postgres:postgres@localhost:5432/kantemba360_test?sslmode=disable

help:
	@echo "make dev             Start Postgres, migrations, API, worker and dashboard (Docker)"
	@echo "make down            Stop everything"
	@echo "make logs            Follow API and worker logs"
	@echo "make migrate         Apply database migrations"
	@echo "make migrate-down    Roll back the latest migration"
	@echo "make migrate-status  List migrations"
	@echo "make test            Backend tests (needs Postgres from make dev) and dashboard build"
	@echo "make build           Build the backend image and the dashboard"

dev:
	docker compose up --build

down:
	docker compose down

logs:
	docker compose logs -f api worker

migrate:
	docker compose run --rm --build migrate /app/migrate up

migrate-down:
	docker compose run --rm --build migrate /app/migrate down

migrate-status:
	docker compose run --rm --build migrate /app/migrate status

test: test-backend test-frontend

test-backend:
	cd backend && go vet ./... && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./...

test-frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm build

build:
	docker compose build
	cd frontend && pnpm install --frozen-lockfile && pnpm build
