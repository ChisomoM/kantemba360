-- +goose Up
-- Phase 2: catalogue, carts and orders. Money is whole ngwee in BIGINT.

CREATE TABLE categories (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    name        TEXT NOT NULL,
    sort_order  INT NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT true
);
CREATE INDEX idx_categories_tenant ON categories (tenant_id, sort_order) WHERE deleted_at IS NULL;

CREATE TABLE products (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ,
    tenant_id     UUID NOT NULL REFERENCES tenants (id),
    category_id   UUID REFERENCES categories (id),
    name          TEXT NOT NULL,
    description   TEXT NOT NULL DEFAULT '',
    price_ngwee   BIGINT NOT NULL CHECK (price_ngwee >= 0),
    track_stock   BOOLEAN NOT NULL DEFAULT true,
    stock_qty     INT NOT NULL DEFAULT 0 CHECK (stock_qty >= 0), -- used when the product has no variants
    is_active     BOOLEAN NOT NULL DEFAULT true,
    sort_order    INT NOT NULL DEFAULT 0,
    unspsc_code   TEXT NOT NULL DEFAULT '', -- Smart Invoice item classification (v2)
    tax_category  TEXT NOT NULL DEFAULT ''  -- Smart Invoice tax label (v2)
);
CREATE INDEX idx_products_tenant ON products (tenant_id, category_id, sort_order) WHERE deleted_at IS NULL;

-- A size or colour. When a product has variants, stock and an optional price
-- override live here.
CREATE TABLE product_variants (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ,
    tenant_id    UUID NOT NULL REFERENCES tenants (id),
    product_id   UUID NOT NULL REFERENCES products (id),
    name         TEXT NOT NULL,
    price_ngwee  BIGINT CHECK (price_ngwee >= 0), -- NULL means the product's price
    stock_qty    INT NOT NULL DEFAULT 0 CHECK (stock_qty >= 0),
    is_active    BOOLEAN NOT NULL DEFAULT true,
    sort_order   INT NOT NULL DEFAULT 0
);
CREATE INDEX idx_product_variants_product ON product_variants (product_id, sort_order) WHERE deleted_at IS NULL;

CREATE TABLE product_images (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    product_id  UUID NOT NULL REFERENCES products (id),
    url         TEXT NOT NULL,           -- public https link WhatsApp can fetch
    storage_key TEXT NOT NULL DEFAULT '', -- set when the file is in our own storage
    sort_order  INT NOT NULL DEFAULT 0
);
CREATE INDEX idx_product_images_product ON product_images (product_id, sort_order) WHERE deleted_at IS NULL;

-- One open cart per customer.
CREATE TABLE carts (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ,
    tenant_id    UUID NOT NULL REFERENCES tenants (id),
    customer_id  UUID NOT NULL REFERENCES customers (id),
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'ordered', 'abandoned')),
    fulfilment   TEXT NOT NULL DEFAULT '' CHECK (fulfilment IN ('', 'pickup', 'delivery')),
    address      TEXT NOT NULL DEFAULT '',
    expires_at   TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_carts_open ON carts (tenant_id, customer_id) WHERE status = 'open' AND deleted_at IS NULL;

CREATE TABLE cart_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    tenant_id        UUID NOT NULL REFERENCES tenants (id),
    cart_id          UUID NOT NULL REFERENCES carts (id),
    product_id       UUID NOT NULL REFERENCES products (id),
    variant_id       UUID REFERENCES product_variants (id),
    qty              INT NOT NULL CHECK (qty > 0),
    unit_price_ngwee BIGINT NOT NULL CHECK (unit_price_ngwee >= 0) -- price when added; checkout uses the current price
);
CREATE UNIQUE INDEX ux_cart_items_line ON cart_items (cart_id, product_id, COALESCE(variant_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE deleted_at IS NULL;

-- Order numbers count up per shop.
CREATE TABLE order_counters (
    tenant_id   UUID PRIMARY KEY REFERENCES tenants (id),
    last_number BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE orders (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at         TIMESTAMPTZ,
    tenant_id          UUID NOT NULL REFERENCES tenants (id),
    number             BIGINT NOT NULL,
    customer_id        UUID NOT NULL REFERENCES customers (id),
    conversation_id    UUID REFERENCES conversations (id),
    cart_id            UUID REFERENCES carts (id),
    status             TEXT NOT NULL CHECK (status IN ('draft', 'awaiting_payment', 'paid', 'preparing', 'ready', 'completed', 'cancelled', 'payment_failed')),
    currency           CHAR(3) NOT NULL DEFAULT 'ZMW',
    subtotal_ngwee     BIGINT NOT NULL,
    delivery_fee_ngwee BIGINT NOT NULL DEFAULT 0,
    total_ngwee        BIGINT NOT NULL,
    fulfilment         TEXT NOT NULL CHECK (fulfilment IN ('pickup', 'delivery')),
    address            TEXT NOT NULL DEFAULT '',
    note               TEXT NOT NULL DEFAULT '',
    idempotency_key    TEXT NOT NULL,
    buyer_tpin         TEXT NOT NULL DEFAULT '',
    zra_receipt_no     TEXT NOT NULL DEFAULT '', -- Smart Invoice (v2)
    zra_qr             TEXT NOT NULL DEFAULT '', -- Smart Invoice (v2)
    stock_released     BOOLEAN NOT NULL DEFAULT false,
    placed_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_orders_idempotency ON orders (tenant_id, idempotency_key);
CREATE UNIQUE INDEX ux_orders_number ON orders (tenant_id, number);
CREATE INDEX idx_orders_status ON orders (tenant_id, status, placed_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_orders_customer ON orders (tenant_id, customer_id, placed_at DESC);

CREATE TABLE order_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    tenant_id        UUID NOT NULL REFERENCES tenants (id),
    order_id         UUID NOT NULL REFERENCES orders (id),
    product_id       UUID NOT NULL REFERENCES products (id),
    variant_id       UUID REFERENCES product_variants (id),
    name             TEXT NOT NULL, -- product and variant name at the time of the order
    qty              INT NOT NULL CHECK (qty > 0),
    unit_price_ngwee BIGINT NOT NULL,
    line_total_ngwee BIGINT NOT NULL,
    unspsc_code      TEXT NOT NULL DEFAULT '',
    tax_category     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_order_items_order ON order_items (order_id);

-- Every status change, for the audit trail.
CREATE TABLE order_events (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ,
    tenant_id    UUID NOT NULL REFERENCES tenants (id),
    order_id     UUID NOT NULL REFERENCES orders (id),
    from_status  TEXT NOT NULL DEFAULT '',
    to_status    TEXT NOT NULL,
    actor        TEXT NOT NULL, -- customer, user:<id>, system, payment
    note         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_order_events_order ON order_events (order_id, created_at);

-- +goose Down
DROP TABLE IF EXISTS order_events;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS order_counters;
DROP TABLE IF EXISTS cart_items;
DROP TABLE IF EXISTS carts;
DROP TABLE IF EXISTS product_images;
DROP TABLE IF EXISTS product_variants;
DROP TABLE IF EXISTS products;
DROP TABLE IF EXISTS categories;
