-- Row-level security: a second lock behind the tenant_id filter in code.
--
-- Signed-in API requests run in a transaction as the kantemba_app role with
-- app.tenant_id set to the shop (see middleware.TenantTx). Postgres then
-- only shows and accepts that shop's rows in the tables below, even if a
-- query forgets its tenant filter. The table owner (migrations, workers,
-- webhooks, signup) is not affected, because those run across shops.
--
-- If the database user may not create roles, the role step is skipped with
-- a notice and the API runs without this lock (it logs a warning at start).

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kantemba_app') THEN
        BEGIN
            CREATE ROLE kantemba_app NOLOGIN;
        EXCEPTION WHEN insufficient_privilege THEN
            RAISE NOTICE 'row-level security role not created: %', SQLERRM;
        END;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kantemba_app') THEN
        BEGIN
            EXECUTE format('GRANT kantemba_app TO %I', current_user);
        EXCEPTION WHEN others THEN
            RAISE NOTICE 'could not grant kantemba_app to %: %', current_user, SQLERRM;
        END;
        GRANT USAGE ON SCHEMA public TO kantemba_app;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO kantemba_app;
        GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO kantemba_app;
        ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO kantemba_app;
        ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO kantemba_app;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'audit_logs', 'cart_items', 'carts', 'categories', 'channel_accounts', 'conversations',
        'customers', 'login_codes', 'messages', 'order_counters', 'order_events', 'order_items',
        'orders', 'password_reset_tokens', 'payment_requests', 'permissions', 'product_images',
        'product_variants', 'products', 'refresh_tokens', 'roles', 'shops', 'users'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY tenant_isolation ON %I
            USING (current_user <> 'kantemba_app'
                   OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
            WITH CHECK (current_user <> 'kantemba_app'
                   OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'audit_logs', 'cart_items', 'carts', 'categories', 'channel_accounts', 'conversations',
        'customers', 'login_codes', 'messages', 'order_counters', 'order_events', 'order_items',
        'orders', 'password_reset_tokens', 'payment_requests', 'permissions', 'product_images',
        'product_variants', 'products', 'refresh_tokens', 'roles', 'shops', 'users'
    ] LOOP
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format('ALTER TABLE %I DISABLE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;
-- +goose StatementEnd
