# WhatsApp setup

Phase 1 talks to Meta's WhatsApp Cloud API. The code runs and is tested
without any Meta account (recorded webhooks and a mock of the Graph API), but
to send and receive real messages you need a Meta developer app. This page
lists what to set up there and where each value goes.

## What KaNtemba360 needs

| Value | Where it comes from | Where it goes |
| --- | --- | --- |
| Verify token | Any long random string you make up | `WHATSAPP_VERIFY_TOKEN`, and Meta's webhook settings |
| App secret | Meta app > App settings > Basic > App secret | `WHATSAPP_APP_SECRET` |
| Phone number ID | Meta app > WhatsApp > API Setup | Connect call, or `WHATSAPP_ADMIN_PHONE_NUMBER_ID` |
| WhatsApp Business Account ID | Same page | Connect call |
| Access token | Same page (temporary), or a system user token | Connect call, or `WHATSAPP_ADMIN_ACCESS_TOKEN` |

Webhooks are refused (HTTP 503) until `WHATSAPP_APP_SECRET` is set, and any
webhook whose `X-Hub-Signature-256` doesn't match the app secret gets 401.

## Steps in Meta

1. In the Meta developer site, create an app of the Business type and add the
   WhatsApp product. Meta gives the app a test phone number and a WhatsApp
   Business Account.
2. On WhatsApp > API Setup, note the test number's **Phone number ID** and the
   **WhatsApp Business Account ID**, and copy the **temporary access token**.
   That token lasts about 24 hours. For a token that lasts, create a system
   user in Meta Business Settings, give it the app and the WhatsApp account,
   and generate a token with `whatsapp_business_messaging` and
   `whatsapp_business_management`.
3. Still on API Setup, add the phones you'll test from to the test number's
   recipient list. The test number only talks to those phones.
4. Put the API on a public HTTPS address (the VPS with a domain and TLS, or a
   tunnel such as ngrok or cloudflared to your laptop).
5. On WhatsApp > Configuration, set the callback URL to
   `https://<your-host>/webhooks/whatsapp` and the verify token to your
   `WHATSAPP_VERIFY_TOKEN`, then Verify and save. Meta calls the URL once
   with the token; the API answers with Meta's challenge.
6. Under webhook fields, subscribe to **messages** (incoming messages and
   delivery receipts) and **message_template_status_update** (Meta's review
   results for message templates).

## Connect the number

A Meta test number can be used one way at a time.

**As a shop's number** (customers chat with the shop). Sign in to the
dashboard as the shop owner, open WhatsApp and fill in the three values. Or
call the API:

```bash
curl -X POST https://<your-host>/api/v1/channels/whatsapp \
  -H "Authorization: Bearer <owner access token>" \
  -H "Content-Type: application/json" \
  -d '{"phone_number_id":"<id>","waba_id":"<id>","access_token":"<token>"}'
```

The API checks the token with Meta before saving it, stores it encrypted, and
never returns it. One number per shop; `DELETE /api/v1/channels/<id>`
disconnects it. If the token changes, disconnect and connect again.

**As the KaNtemba360 admin number** (shop owners message it, and it
recognises them by their WhatsApp number). Set
`WHATSAPP_ADMIN_PHONE_NUMBER_ID` and `WHATSAPP_ADMIN_ACCESS_TOKEN` and
restart the API and worker. No shop can connect this number. Set
`WHATSAPP_ADMIN_WABA_ID` too, so its message templates (owner notices after
24 hours) go to Meta for review.

## Try it

With the API and the worker running, send "hi" to the number from a phone on
the recipient list:

- Shop number: you get "You said: hi" back (the AI agent replaces this echo
  in a later phase), and the chat shows in `GET /api/v1/conversations`.
- Admin number: the owner of a shop gets a hello naming their shop; any other
  number is told how to sign up.

A reply from the dashboard (`POST /api/v1/conversations/<id>/messages`)
switches the conversation to a person and the bot stops answering it;
`PUT /api/v1/conversations/<id>/mode` with `{"mode":"bot"}` hands it back.
Meta only allows free text within 24 hours of the customer's last message;
after that the API answers 409, and order updates go out as approved
message templates instead (see "Message templates" in the README).

## Without Meta

Send a recorded webhook signed with your app secret:

```bash
BODY=$(cat pkg/whatsapp/testdata/text.json)
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$WHATSAPP_APP_SECRET" | sed 's/^.* //')
curl -X POST http://localhost:8080/webhooks/whatsapp \
  -H "Content-Type: application/json" \
  -H "X-Hub-Signature-256: sha256=$SIG" \
  --data-binary "$BODY"
```

It is stored and processed, but the reply fails to send unless
`WHATSAPP_GRAPH_URL` points at something that answers like Meta. The test in
`internal/wiring/whatsapp_test.go` does exactly that.

## How a message flows

1. `POST /webhooks/whatsapp` checks the signature, stores each message and
   receipt in `inbound_events` (once per WhatsApp message ID, so Meta's
   retries are harmless), queues a job and answers 200 straight away.
2. The worker finds the shop by phone number ID, saves the customer,
   conversation and message, and keeps the 24-hour window up to date.
3. In bot mode the responder's reply is saved as a pending message and a send
   job is queued; the send job calls Meta through the channel adapter and
   records the result. Receipts then move it to delivered and read.
