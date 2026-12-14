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

Hosted on a VPS with the same Compose file. Set `JWT_SECRET`, `SECRETS_KEY`
and `DB_PASSWORD` in a `.env` file next to `docker-compose.yml` (see
`backend/.env.example`); the defaults in the Compose file are for local use only.
