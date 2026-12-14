-- +goose Up
-- One shops row per tenant. Money columns elsewhere use BIGINT ngwee with this currency.
CREATE TABLE shops (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    tenant_id        UUID NOT NULL REFERENCES tenants (id),
    display_name     TEXT NOT NULL,
    slug             TEXT NOT NULL,
    currency         CHAR(3) NOT NULL DEFAULT 'ZMW',
    contact_phone    TEXT NOT NULL DEFAULT '',          -- E.164; the shop's WhatsApp number lives in channel_accounts (Phase 1)
    description      TEXT NOT NULL DEFAULT '',
    hours            JSONB NOT NULL DEFAULT '{}'::jsonb, -- e.g. {"mon":[["08:00","17:00"]]}
    delivery_options JSONB NOT NULL DEFAULT '{"pickup": true, "delivery": false}'::jsonb,
    tpin             TEXT NOT NULL DEFAULT '',          -- ZRA TPIN, for Smart Invoice later
    branch_code      TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'closed'))
);
CREATE UNIQUE INDEX ux_shops_tenant ON shops (tenant_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_shops_slug ON shops (slug);
CREATE INDEX idx_shops_deleted_at ON shops (deleted_at);

-- +goose Down
DROP TABLE IF EXISTS shops;
