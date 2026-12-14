-- +goose Up
-- Phase 5: running a shop from WhatsApp.

-- A shop can stop taking orders for a while (closed for the day) without
-- leaving the platform. Customers can still look around.
ALTER TABLE shops ADD COLUMN accepting_orders BOOLEAN NOT NULL DEFAULT true;

-- One row per WhatsApp number that writes to the admin number: which shop
-- it is working on and what the seller bot is waiting for. Platform level,
-- because one owner can run several shops.
CREATE TABLE seller_sessions (
    wa_id             TEXT PRIMARY KEY,
    tenant_id         UUID REFERENCES tenants (id),
    state             JSONB NOT NULL DEFAULT '{}',
    window_expires_at TIMESTAMPTZ,  -- free text can be sent until then
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE seller_sessions;
ALTER TABLE shops DROP COLUMN accepting_orders;
