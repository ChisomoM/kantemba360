# KaNtemba360. Run these from the repo root.
.PHONY: help dev down logs migrate migrate-down migrate-status test test-backend test-frontend build prod-up prod-deploy prod-logs prod-ps prod-backup prod-psql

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
	@echo ""
	@echo "On the VPS (deploy/DEPLOY.md):"
	@echo "make prod-up         Build and start production"
	@echo "make prod-deploy     Pull main and redeploy"
	@echo "make prod-logs       Follow Caddy, API and worker logs"
	@echo "make prod-ps         Show services and health"
	@echo "make prod-backup     Back up the database and photos now"
	@echo "make prod-psql       psql on the production database"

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

PROD = docker compose -f deploy/compose.yml --env-file deploy/.env

prod-up:
	@test -f deploy/.env || (echo "deploy/.env is missing: copy deploy/.env.example and fill it in" && exit 1)
	$(PROD) up -d --build

prod-deploy:
	deploy/deploy.sh

prod-logs:
	$(PROD) logs -f --tail 100 caddy api worker

prod-ps:
	$(PROD) ps

prod-backup:
	deploy/backup.sh

prod-psql:
	$(PROD) exec postgres psql -U postgres -d kantemba360
