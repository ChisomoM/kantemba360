-- +goose Up
-- Phase 5: message templates, the only messages WhatsApp lets a business
-- send more than 24 hours after the person last wrote.

-- One row per template per WhatsApp Business Account (a shop's own account,
-- or the admin number's). Platform level: templates belong to the business
-- account, and the admin account has no tenant.
CREATE TABLE message_templates (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    waba_id      TEXT NOT NULL,
    name         TEXT NOT NULL,
    language     TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'PENDING', -- Meta's review status
    meta_id      TEXT NOT NULL DEFAULT '',
    reason       TEXT NOT NULL DEFAULT '',        -- why it was rejected or paused
    error        TEXT NOT NULL DEFAULT '',        -- why submitting it failed
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (waba_id, name, language)
);

-- Template review results arrive by webhook like messages do.
ALTER TABLE inbound_events DROP CONSTRAINT inbound_events_kind_check;
ALTER TABLE inbound_events ADD CONSTRAINT inbound_events_kind_check
    CHECK (kind IN ('message', 'status', 'template'));

-- +goose Down
DELETE FROM inbound_events WHERE kind = 'template';
ALTER TABLE inbound_events DROP CONSTRAINT inbound_events_kind_check;
ALTER TABLE inbound_events ADD CONSTRAINT inbound_events_kind_check
    CHECK (kind IN ('message', 'status'));
DROP TABLE message_templates;
