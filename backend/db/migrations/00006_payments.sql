-- +goose Up
-- Phase 3: mobile money payment prompts. One row per prompt sent to a
-- customer's phone; an order can have several (retries).

CREATE TABLE payment_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    tenant_id       UUID NOT NULL REFERENCES tenants (id),
    order_id        UUID NOT NULL REFERENCES orders (id),
    provider        TEXT NOT NULL,
    reference       TEXT NOT NULL,          -- ours, sent to the gateway; unique across the platform
    provider_ref    TEXT NOT NULL DEFAULT '', -- the gateway's id for it
    msisdn          TEXT NOT NULL,          -- the mobile money number charged, e.g. 260971234567
    amount_ngwee    BIGINT NOT NULL CHECK (amount_ngwee > 0),
    currency        CHAR(3) NOT NULL DEFAULT 'ZMW',
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed', 'expired')),
    failure_reason  TEXT NOT NULL DEFAULT '',
    sent_at         TIMESTAMPTZ,            -- when the gateway accepted the request
    expires_at      TIMESTAMPTZ NOT NULL,
    completed_at    TIMESTAMPTZ
);
CREATE UNIQUE INDEX ux_payment_requests_reference ON payment_requests (reference);
-- At most one prompt waiting per order.
CREATE UNIQUE INDEX ux_payment_requests_pending ON payment_requests (order_id) WHERE status = 'pending' AND deleted_at IS NULL;
CREATE INDEX idx_payment_requests_order ON payment_requests (tenant_id, order_id, created_at DESC);

-- Every callback the gateway sends, kept as received (platform level:
-- the tenant is only known once the reference is matched).
CREATE TABLE payment_callbacks (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    received_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    provider           TEXT NOT NULL,
    signature_ok       BOOLEAN NOT NULL,
    reference          TEXT NOT NULL DEFAULT '',
    payment_request_id UUID REFERENCES payment_requests (id),
    body               TEXT NOT NULL,
    outcome            TEXT NOT NULL DEFAULT '' -- what we did with it
);
CREATE INDEX idx_payment_callbacks_reference ON payment_callbacks (reference);

-- +goose Down
DROP TABLE payment_callbacks;
DROP TABLE payment_requests;
