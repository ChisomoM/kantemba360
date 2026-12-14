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

Postgres row-level security is a second lock behind that filter. Each
signed-in or X-Tenant request runs in one transaction as the `kantemba_app`
role with `app.tenant_id` set, so the database only shows and accepts that
shop's rows, even for a query that forgets its filter. The answer is held
until the transaction commits. Migration 00011 creates the role and the
policies; if the database user can't create or switch to the role, the API
logs a warning at start and runs on the code's filter alone. Workers,
webhooks and signup run as the table owner, across shops, as before.
`seller_sessions` is shared across shops and stays unlocked.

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
| POST | `/api/v1/auth/whatsapp/code` | Needs `X-Tenant`; sends a 6-digit sign-in code to that team member's WhatsApp from the admin number; always answers 200 (503 if the admin number isn't set up) |
| POST | `/api/v1/auth/whatsapp/login` | Needs `X-Tenant`; `{phone, code}` returns a session |
| POST | `/api/v1/auth/refresh` | Rotates the refresh token |
| POST | `/api/v1/auth/logout` | Revokes the refresh token |
| GET | `/api/v1/auth/me` | Signed-in user |
| GET, PUT | `/api/v1/shops/me` | The signed-in user's shop |
| GET | `/api/v1/health` | Checks the database |
| GET, POST | `/webhooks/whatsapp` | Meta's webhook: verify handshake and signed events |
| GET | `/api/v1/channels` | The shop's connected numbers (no tokens) |
| POST | `/api/v1/channels/whatsapp` | Connect a WhatsApp number (checked with Meta) |
| DELETE | `/api/v1/channels/:id` | Disconnect it |
| GET | `/api/v1/channels/templates` | The shop's message templates and their review status |
| POST | `/api/v1/channels/templates/sync` | Ask Meta again for the templates' status |
| GET, POST | `/api/v1/staff` | The shop's team; add someone (returns their set-password link) |
| PUT, DELETE | `/api/v1/staff/:id` | Change role, details or sign-in; remove. The shop keeps one active owner |
| POST | `/api/v1/staff/:id/invite` | A new set-password link |
| GET | `/api/v1/conversations` | Customer chats, newest first |
| GET | `/api/v1/conversations/:id` | One chat |
| GET | `/api/v1/conversations/:id/messages` | Its messages, oldest first |
| POST | `/api/v1/conversations/:id/messages` | Reply as staff; takes the chat over from the bot |
| PUT | `/api/v1/conversations/:id/mode` | `bot` or `human` |
| GET, POST | `/api/v1/categories` | Product categories, with product counts |
| PUT, DELETE | `/api/v1/categories/:id` | Rename or delete (its products keep, with no category) |
| GET | `/api/v1/products` | `?category_id=` (or `none`), `q`, `offset`, `limit`; returns `{items, total}` |
| GET, PUT, DELETE | `/api/v1/products/:id` | One product with its options and photos |
| POST | `/api/v1/products` | Prices in ngwee (K1 = 100); options may have their own price and stock |
| PUT | `/api/v1/products/:id/stock` | Set stock for the product or one option |
| POST | `/api/v1/products/:id/images` | Upload (`file`, JPEG or PNG, 5 MB) or `{"url": "https://..."}` |
| DELETE | `/api/v1/products/:id/images/:image_id` | Remove a photo |
| GET | `/api/v1/orders` | `?status=paid,preparing`, `offset`, `limit`; returns `{items, total}` |
| GET | `/api/v1/orders/:id` | One order with its history |
| PUT | `/api/v1/orders/:id/status` | Move it on; the customer is told in WhatsApp |
| GET | `/api/v1/orders/:id/payments` | Mobile money prompts for the order, newest first |
| POST | `/api/v1/orders/:id/payments` | Send a prompt; `{"msisdn": ""}` reuses the last number, else the customer's WhatsApp number |
| POST | `/webhooks/payments/:provider` | Gateway callbacks (public, signed) |
| GET | `/files/media/...` | Uploaded photos (local storage) |

Responses are `{"status": 0, "message": "success", "data": ...}`; errors have
a non-zero status and a message.

Sessions: a 15-minute access JWT plus a 30-day refresh token that changes on
every refresh. Using an old refresh token again signs the user out everywhere.

WhatsApp setup and the message flow: [docs/WHATSAPP_SETUP.md](docs/WHATSAPP_SETUP.md).

## Ordering in WhatsApp

Customers order with buttons and lists (`modules/flows`): browse categories,
open a product (photo, price, description), add to cart, check out, pick
pickup or delivery (typing an address or sharing a location), and confirm.
Confirming places the order in one transaction: it prices every line again,
takes stock with a guarded update (so two customers can't both get the last
one), numbers the order per shop and messages the shop's owners on the admin
number. A second tap on Confirm returns the same order. Cancelling an order
puts its stock back once.

Order statuses: `awaiting_payment`, `payment_failed`, `paid`, `preparing`,
`ready`, `completed`, `cancelled`. The allowed moves are in
`modules/orders/models.go`. The shop can also mark an order paid by hand, for
example cash on pickup.

## AI assistant

Free text that isn't a command (`menu`, `cart`, `orders`, `help` and so on)
goes to the shop assistant (`modules/flows/assistant.go`) when
`ANTHROPIC_API_KEY` is set; without it, free text gets the menu. It runs on
Claude Haiku (`AI_MODEL`, default `claude-haiku-5-5`) through `pkg/llm`, a
small interface the modules use so the model can change and tests can use a
fake. The assistant sees the shop's details, the customer's cart and the last
12 messages, and has these tools: search products, product details, add to
cart, view cart, change a cart line, start checkout, my orders, pay for an
order, and talk to the shop.

It never places an order or takes money by itself. `start_checkout` ends the
reply on the flow's own pickup/delivery and Confirm buttons, and
`pay_for_order` sends the same mobile money prompt as the Try again button,
only for the customer's own order that is waiting for payment. If the model
declines, fails or times out (45 seconds), the customer gets the menu.
Each turn logs its steps, tools and token counts. Voice notes get a polite
"please type".

`go test ./modules/flows -run TestAssistantEval -v` with `AI_EVAL=1` and
`ANTHROPIC_API_KEY` set runs a few English, Bemba and Nyanja cases against the
real API (it costs a little) and prints the replies to read.

## Seller desk on WhatsApp

Owners run their shop from the one KaNtemba360 admin number
(`WHATSAPP_ADMIN_PHONE_NUMBER_ID`). The admin number knows an owner by the
WhatsApp number on their account; anyone else is pointed to signup. The desk
(`modules/sellerdesk`) answers with a menu and understands taps and a few
words (`menu`, `orders`, `stock`, `open`, `close`, `chats`, `switch`,
`cancel`):

- **Orders:** today's paid total and the orders that need the shop. Each one
  has buttons for its next step (preparing, ready, collected or delivered);
  cancelling asks first. The customer is told of each change. New and paid
  orders reach the owner with the same buttons.
- **Stock:** lowest stock first; tap a product (or one of its options) and
  type the new number, or tap Sold out. `stock rice` finds one.
- **Open or close the shop:** a closed shop (`shops.accepting_orders`) can
  still be browsed, but checkout says it isn't taking orders and keeps the cart.
- **Add a product from a photo:** the owner sends a photo with a caption
  like `Rice 25kg K450, 10 in stock`. The caption is read for name, price and
  stock, and with `ANTHROPIC_API_KEY` set the model also suggests a cleaner
  name, a category and a one-line description. A price or stock the owner
  typed always wins, and the model never sets a price that wasn't stated. The
  owner checks the draft, can type fixes (`price 400`, `stock 8`,
  `category Groceries`) and taps Save.
- **Customer chats:** when a customer asks for a person, or writes while a
  person has the chat, the owner gets the message with Reply and Hand to the
  bot buttons. After Reply, what the owner types goes to the customer from the
  shop's number until they tap Done.

Every button carries the shop it is about, so an owner with several shops
can tap an old message safely; `switch` changes the shop the words act on.
What the desk is waiting for is kept per number in `seller_sessions`.

WhatsApp only lets the admin number write freely to an owner within 24 hours
of the owner's last message there. After that the owner gets a message
template instead (next section).

## Signing in with a WhatsApp code

Anyone on a shop's team with a phone number on their profile can sign in
with a code instead of a password. The code is 6 digits, works for 10
minutes and once, and only its HMAC is stored (`login_codes`). A person can
ask for one code a minute and five an hour; a new code cancels the old one,
and five wrong tries cancel a code.

The code goes from the admin number as plain text when the person wrote to
the admin number in the last 24 hours. Otherwise it goes as the
`kt_login_code` authentication template once Meta approves it. Until then,
someone outside the window gets no code, so the dashboard keeps email and
password sign-in as well.

## Message templates

WhatsApp lets a business send free messages only within 24 hours of the
person's last message. After that it may only send a template that Meta has
approved. KaNtemba360's templates are defined in code
(`modules/templates/catalog.go`):

- **Each shop's account** (customers): order paid, preparing, ready for
  pickup, on its way, complete and cancelled.
- **The admin number's account** (owners): new order, order paid, a customer
  waiting for a reply, a general notice that carries any other seller bot
  message on one line, and a one-time sign-in code.

Connecting a shop's number with its WhatsApp Business Account id queues a
sync that submits the shop set for review. The worker syncs every account
when it starts and every 6 hours, submitting what Meta doesn't have and
refreshing review status. Meta's `message_template_status_update` webhooks
(subscribe the app to that field next to `messages`) keep `message_templates`
current in between. Set `WHATSAPP_ADMIN_WABA_ID` for the admin number's set.

Senders fall back to a template only once it is approved: an order update to
a customer whose window has closed goes as the matching template, and owner
notices use the owner's window from `seller_sessions`. With no approved
template the message is skipped and logged. The dashboard API lists a
shop's templates and their status (`GET /api/v1/channels/templates`) and can
ask for a fresh check (`POST /api/v1/channels/templates/sync`).

Meta won't let an approved template's wording change, so new wording needs a
new name.

## Payments

Placing an order sends a mobile money prompt to the customer's WhatsApp
number (or asks for a number when theirs isn't Zambian). `modules/payments`
keeps one row per prompt in `payment_requests` and follows it two ways: the
gateway's signed callback (`/webhooks/payments/:provider`, every callback is
kept in `payment_callbacks`) and a status check every `PAYMENT_POLL_EVERY`.
A prompt nobody answers in `PAYMENT_TIMEOUT` expires. Whichever result comes
first settles the prompt, once, under a row lock: success moves the order to
`paid` and tells the customer and the owners; failure or expiry moves it to
`payment_failed` and gives the customer Try again, Another number and Cancel
order buttons. Money that arrives for an order that's already cancelled, or an
amount that doesn't match, is never marked paid; the owners are told instead.

The gateway sits behind `pkg/payments.Provider`. Until one is chosen,
`PAYMENT_PROVIDER=mock` stands in, with no money moving. The mock decides by the
last four digits of the number charged: `0000` fails (not enough money),
`1111` fails (declined), `9999` never answers, anything else succeeds after
`MOCK_PAYMENT_APPROVE_AFTER`. Mock callbacks are signed with
`MOCK_PAYMENT_SECRET` (HMAC-SHA256 of the body, hex, in `X-Mock-Signature`).

Product photos are stored on disk under `FILE_STORAGE_DIR` and served at
`PUBLIC_BASE_URL/files/...`. WhatsApp downloads them from there, so in
production `PUBLIC_BASE_URL` must be the API's public https address, and the
folder belongs in your backups.

## Jobs

Queue a job inside the same transaction as the data it depends on:

```go
app.Queue.EnqueueTx(ctx, tx, shops.ShopCreatedJob{...}, nil)
```

Register its handler in the module's `RegisterWorkers`, and add that to
`internal/wiring.RegisterWorkers`.

A job that returns an error is retried with growing waits, up to its
MaxAttempts (River's default is 25). After the last attempt River sets it
aside (state `discarded`). Every 15 minutes the worker logs any newly set
aside jobs at error level and, when `ALERT_EMAIL` and SMTP are set, emails
a count by kind. ControlHub lists them and can run one again:

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/api/v1/controlhub/jobs/failed` | Newest first, without their arguments (they can hold customers' messages) |
| POST | `/api/v1/controlhub/jobs/:id/retry` | Runs the job again now |

## Usage and limits

`usage_counters` keeps one number per shop, day (Lusaka time) and metric:
`messages_in`, `messages_out`, `template_utility` / `template_marketing` /
`template_authentication` (the templates Meta charges for), `ai_turns`,
`ai_tokens_in`, `ai_tokens_out`, `ai_limited` and `orders_placed`. Messages
from the KaNtemba360 admin number to owners aren't counted against a shop.

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/api/v1/shops/me/usage?from=&to=` | Owners; one shop's counts per day, current month by default |
| GET | `/api/v1/controlhub/usage?from=&to=` | Every shop's totals for the period, for billing |

The assistant stops at `AI_SHOP_TURNS_PER_DAY` answers per shop (default
500) and at `AI_CUSTOMER_TURNS_PER_HOUR` messages from one customer
(default 30); past either, the customer gets the menu with a short note.
The signed-in API also has `API_RATE_LIMIT` requests a minute per IP
(default 600), on top of `AUTH_RATE_LIMIT` for sign-in and signup.

Logs are structured JSON from zap; the assistant logs model, steps, tools
and tokens per turn, and request logs carry the path and status.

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
