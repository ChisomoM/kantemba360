-- +goose Up
-- One-time sign-in codes sent over WhatsApp from the admin number.
-- Only an HMAC of the code is kept.
CREATE TABLE login_codes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    user_id     UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash   TEXT NOT NULL,
    attempts    INT NOT NULL DEFAULT 0,
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ
);
CREATE INDEX idx_login_codes_user ON login_codes (user_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS login_codes;
