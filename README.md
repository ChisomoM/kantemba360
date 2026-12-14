# KaNtemba360

Shops on WhatsApp: customers order in the chat, owners run the shop from
their phone. This repo holds the whole platform.

| Folder | What |
| --- | --- |
| `backend/` | Go API, job worker and migrations (Echo, GORM, Postgres, River) |
| `frontend/` | Seller dashboard (Vite, React, TypeScript, Tailwind, shadcn/ui) |

## Run it

You need Docker. From the repo root:

```bash
make dev
```

That starts Postgres (with pgvector), applies migrations, and runs the API on
http://localhost:8080, the worker, and the dashboard on http://localhost:5173.
Open the dashboard and choose **Open a new shop**.

Other commands: `make help`. To work without Docker, see `backend/README.md`
and `frontend/README.md`.

## Tests

```bash
make dev           # in one terminal, for Postgres
make test          # backend vet and tests, then the dashboard build
```

CI runs the same on every pull request (`.github/workflows/ci.yml`).

## Production

Runs on one VPS with `deploy/compose.yml`: Postgres, the API, the worker and
Caddy, which serves the dashboard over HTTPS on one domain. Setup, updates,
the GitHub Deploy workflow and nightly backups are in
[deploy/DEPLOY.md](deploy/DEPLOY.md). The root `docker-compose.yml` is for
local development only.
