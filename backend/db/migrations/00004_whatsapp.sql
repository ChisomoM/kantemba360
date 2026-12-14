-- +goose Up
-- Phase 1: the WhatsApp loop. Shop numbers, raw webhook events, customers,
-- conversations and messages.

-- Each shop's WhatsApp business number. The webhook finds the shop from
-- phone_number_id before it knows the tenant, so lookups here run unscoped.
CREATE TABLE channel_accounts (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    tenant_id        UUID NOT NULL REFERENCES tenants (id),
    provider         TEXT NOT NULL DEFAULT 'whatsapp',
    phone_number_id  TEXT NOT NULL,             -- Meta's id for the number; routes webhooks
    waba_id          TEXT NOT NULL DEFAULT '',  -- WhatsApp Business Account id
    display_number   TEXT NOT NULL DEFAULT '',
    verified_name    TEXT NOT NULL DEFAULT '',
    token_enc        TEXT NOT NULL,             -- access token, encrypted with SECRETS_KEY; never returned by the API
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled'))
);
CREATE UNIQUE INDEX ux_channel_accounts_number ON channel_accounts (provider, phone_number_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_channel_accounts_tenant ON channel_accounts (tenant_id, provider) WHERE deleted_at IS NULL;
CREATE INDEX idx_channel_accounts_deleted_at ON channel_accounts (deleted_at);

-- One row per webhook item (a message or a delivery receipt). dedupe_key is
-- unique, so a webhook Meta sends twice is stored and processed once.
CREATE TABLE inbound_events (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    received_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at        TIMESTAMPTZ,
    provider            TEXT NOT NULL,
    kind                TEXT NOT NULL CHECK (kind IN ('message', 'status')),
    channel_ref         TEXT NOT NULL,          -- phone_number_id the item was sent to or from
    provider_message_id TEXT NOT NULL,
    dedupe_key          TEXT NOT NULL,          -- message id, or message id + status for receipts
    payload             JSONB NOT NULL,         -- normalised item, with Meta's own JSON under "raw"
    status              TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processed', 'ignored', 'failed')),
    error               TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX ux_inbound_events_dedupe ON inbound_events (provider, dedupe_key);
CREATE INDEX idx_inbound_events_pending ON inbound_events (received_at) WHERE status = 'pending';

CREATE TABLE customers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    tenant_id       UUID NOT NULL REFERENCES tenants (id),
    wa_id           TEXT NOT NULL,              -- WhatsApp id: number without +, e.g. 260971234567
    name            TEXT NOT NULL DEFAULT '',   -- WhatsApp profile name
    language        TEXT NOT NULL DEFAULT '',
    default_address TEXT NOT NULL DEFAULT '',
    buyer_tpin      TEXT NOT NULL DEFAULT ''    -- for Smart Invoice later
);
CREATE UNIQUE INDEX ux_customers_tenant_wa ON customers (tenant_id, wa_id);
CREATE INDEX idx_customers_deleted_at ON customers (deleted_at);

-- One conversation per customer per shop number. mode decides who answers.
CREATE TABLE conversations (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at         TIMESTAMPTZ,
    tenant_id          UUID NOT NULL REFERENCES tenants (id),
    customer_id        UUID NOT NULL REFERENCES customers (id),
    channel_account_id UUID NOT NULL REFERENCES channel_accounts (id),
    mode               TEXT NOT NULL DEFAULT 'bot' CHECK (mode IN ('bot', 'human')),
    assigned_user_id   UUID REFERENCES users (id),
    window_expires_at  TIMESTAMPTZ,             -- free-form replies only before this; templates after
    last_message_at    TIMESTAMPTZ,
    state              JSONB NOT NULL DEFAULT '{}'::jsonb -- where the customer is in the order flow (Phase 2)
);
CREATE UNIQUE INDEX ux_conversations_customer_channel ON conversations (customer_id, channel_account_id);
CREATE INDEX idx_conversations_tenant_last ON conversations (tenant_id, last_message_at DESC);
CREATE INDEX idx_conversations_deleted_at ON conversations (deleted_at);

CREATE TABLE messages (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at          TIMESTAMPTZ,
    tenant_id           UUID NOT NULL REFERENCES tenants (id),
    conversation_id     UUID NOT NULL REFERENCES conversations (id),
    direction           TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    type                TEXT NOT NULL,
    body                TEXT NOT NULL DEFAULT '',  -- text, caption or reply title
    payload             JSONB NOT NULL DEFAULT '{}'::jsonb, -- inbound: normalised message; outbound: what to send
    media_id            TEXT NOT NULL DEFAULT '',  -- provider media id (downloaded in Phase 4)
    provider_message_id TEXT,                      -- empty until the provider accepts an outbound message
    status              TEXT NOT NULL CHECK (status IN ('received', 'pending', 'sent', 'delivered', 'read', 'failed')),
    error               TEXT NOT NULL DEFAULT '',
    sent_by_user_id     UUID REFERENCES users (id), -- staff member who replied; empty for the customer and the bot
    sent_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_messages_provider_id ON messages (tenant_id, provider_message_id) WHERE provider_message_id IS NOT NULL;
CREATE INDEX idx_messages_conversation ON messages (conversation_id, sent_at);
CREATE INDEX idx_messages_deleted_at ON messages (deleted_at);

-- +goose Down
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS inbound_events;
DROP TABLE IF EXISTS channel_accounts;
