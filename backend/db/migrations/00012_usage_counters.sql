-- Daily usage per shop, for billing shops (the platform pays Meta and the
-- AI provider) and for per-shop limits. One row per shop, day and metric;
-- the day is the calendar day in Lusaka.

-- +goose Up
CREATE TABLE usage_counters (
    tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day        DATE NOT NULL,
    metric     TEXT NOT NULL,
    amount     BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, day, metric)
);
CREATE INDEX idx_usage_counters_day ON usage_counters (day);

ALTER TABLE usage_counters ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usage_counters
    USING (current_user <> 'kantemba_app'
           OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (current_user <> 'kantemba_app'
           OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down
DROP TABLE usage_counters;
