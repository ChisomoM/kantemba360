# KaNtemba360 backend

Go 1.26, Echo, GORM on Postgres 16 with pgvector, and River for background jobs.

## Layout

```
cmd/api        HTTP API
cmd/worker     background job worker
cmd/migrate    migrations: up, down, status
internal/wiring  shared setup for the three binaries; module list and routes
db/            connection, tenant scoping, role seeding, migrations (goose)
modules/       feature modules (auth, shops, controlhub, ...)
pkg/           config, queue, secrets, tokens, money, response helpers
```

Every shop is a tenant. Signed-in requests get a database session scoped to
their tenant (`db.ForTenant`), so a module never filters by tenant by hand.

## Run without Docker

```bash
cp .env.example .env        # set JWT_SECRET and SECRETS_KEY
make migrate
make run-api                # in one terminal
make run-worker             # in another
```

Postgres needs the `vector` extension (pgvector). The Docker image
`pgvector/pgvector:pg16` has it.

## Migrations

SQL files in `db/migrations/`, numbered `00001_name.sql`, applied by goose.
The API and worker refuse to start while a migration is pending, so run
`make migrate` (or `make dev`, which does it for you) after pulling.

River's queue tables come from Go migration `00003`, pinned to River schema
version 8. When upgrading River, add a new migration rather than editing it.

## API so far

| Method | Path | Notes |
| --- | --- | --- |
| POST | `/api/v1/shops/signup` | Creates tenant, roles, shop and owner; returns a session |
| POST | `/api/v1/auth/login` | Needs header `X-Tenant: <shop link>` |
| POST | `/api/v1/auth/forgot-password` | Needs `X-Tenant`; always answers 200 |
| POST | `/api/v1/auth/reset-password` | Single-use token from the email |
| POST | `/api/v1/auth/refresh` | Rotates the refresh token |
| POST | `/api/v1/auth/logout` | Revokes the refresh token |
| GET | `/api/v1/auth/me` | Signed-in user |
| GET, PUT | `/api/v1/shops/me` | The signed-in user's shop |
| GET | `/api/v1/health` | Checks the database |
| GET, POST | `/webhooks/whatsapp` | Meta's webhook: verify handshake and signed events |
| GET | `/api/v1/channels` | The shop's connected numbers (no tokens) |
| POST | `/api/v1/channels/whatsapp` | Connect a WhatsApp number (checked with Meta) |
| DELETE | `/api/v1/channels/:id` | Disconnect it |
| GET | `/api/v1/conversations` | Customer chats, newest first |
| GET | `/api/v1/conversations/:id` | One chat |
| GET | `/api/v1/conversations/:id/messages` | Its messages, oldest first |
| POST | `/api/v1/conversations/:id/messages` | Reply as staff; takes the chat over from the bot |
| PUT | `/api/v1/conversations/:id/mode` | `bot` or `human` |

Responses are `{"status": 0, "message": "success", "data": ...}`; errors have
a non-zero status and a message.

Sessions: a 15-minute access JWT plus a 30-day refresh token that changes on
every refresh. Using an old refresh token again signs the user out everywhere.

WhatsApp setup and the message flow: [docs/WHATSAPP_SETUP.md](docs/WHATSAPP_SETUP.md).

## Jobs

Queue a job inside the same transaction as the data it depends on:

```go
app.Queue.EnqueueTx(ctx, tx, shops.ShopCreatedJob{...}, nil)
```

Register its handler in the module's `RegisterWorkers`, and add that to
`internal/wiring.RegisterWorkers`.

## Money and secrets

Store money as `BIGINT` ngwee (`pkg/money.Ngwee`). Encrypt tokens and other
secrets before storing them with `app.Secrets` (AES-256-GCM, key from
`SECRETS_KEY`; losing the key makes stored secrets unreadable).

## Tests

```bash
make test   # TEST_DATABASE_URL defaults to the kantemba360_test database from make dev
```

The integration test in `internal/wiring` wipes that database's public schema.

## New module

`make new-module NAME=catalog`, then follow the printed steps.
