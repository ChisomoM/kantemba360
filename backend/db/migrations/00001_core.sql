-- +goose Up
-- Core platform schema: tenants (one per shop), users, RBAC, audit, sessions.
-- tenant_id is UUID everywhere and references tenants(id).

-- pgvector is needed from Phase 2 (product search embeddings). Creating it here
-- makes a Postgres without pgvector fail early instead of half way through v1.
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE tenants (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_active   BOOLEAN NOT NULL DEFAULT true,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb
);
-- Slugs are never reused, even after a soft delete, so old links can't point at a new shop.
CREATE UNIQUE INDEX ux_tenants_slug ON tenants (slug);
CREATE INDEX idx_tenants_deleted_at ON tenants (deleted_at);

-- Platform operators (ControlHub). Not tenant-scoped.
CREATE TABLE company_admins (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ,
    email         TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    is_active     BOOLEAN NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX ux_company_admins_email ON company_admins (email) WHERE deleted_at IS NULL;

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ,
    tenant_id     UUID NOT NULL REFERENCES tenants (id),
    email         TEXT NOT NULL,
    phone         TEXT,                 -- E.164, e.g. +260971234567; WhatsApp sign-in comes in Phase 1
    password_hash TEXT NOT NULL DEFAULT '',
    first_name    TEXT NOT NULL DEFAULT '',
    last_name     TEXT NOT NULL DEFAULT '',
    is_active     BOOLEAN NOT NULL DEFAULT true,
    role_slug     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_users_tenant_id ON users (tenant_id);
CREATE INDEX idx_users_role_slug ON users (role_slug);
CREATE INDEX idx_users_deleted_at ON users (deleted_at);
CREATE UNIQUE INDEX ux_users_tenant_email ON users (tenant_id, email) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_users_tenant_phone ON users (tenant_id, phone) WHERE deleted_at IS NULL AND phone IS NOT NULL;

CREATE TABLE roles (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    name        TEXT NOT NULL DEFAULT '',
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_system   BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX idx_roles_tenant_id ON roles (tenant_id);
CREATE INDEX idx_roles_deleted_at ON roles (deleted_at);
CREATE UNIQUE INDEX ux_roles_tenant_slug ON roles (tenant_id, slug) WHERE deleted_at IS NULL;

CREATE TABLE permissions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    code        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_permissions_tenant_id ON permissions (tenant_id);
CREATE INDEX idx_permissions_deleted_at ON permissions (deleted_at);
CREATE UNIQUE INDEX ux_permissions_tenant_code ON permissions (tenant_id, code) WHERE deleted_at IS NULL;

CREATE TABLE role_permissions (
    role_id       UUID NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES permissions (id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE user_permission_overrides (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ,
    user_id       UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES permissions (id) ON DELETE CASCADE,
    granted       BOOLEAN NOT NULL DEFAULT true,
    granted_by    UUID,
    granted_at    TIMESTAMPTZ,
    reason        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_user_permission_overrides_user_id ON user_permission_overrides (user_id);
CREATE INDEX idx_user_permission_overrides_permission_id ON user_permission_overrides (permission_id);

-- Audit rows outlive the users they mention, so user_id has no foreign key.
-- It is NULL for actions taken by the bot or the worker.
CREATE TABLE audit_logs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    tenant_id   UUID NOT NULL REFERENCES tenants (id),
    user_id     UUID,
    action      TEXT NOT NULL DEFAULT '',
    resource    TEXT NOT NULL DEFAULT '',
    resource_id TEXT NOT NULL DEFAULT '',
    details     TEXT NOT NULL DEFAULT '',
    ip_address  TEXT NOT NULL DEFAULT '',
    user_agent  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_audit_logs_tenant_created ON audit_logs (tenant_id, created_at DESC);
CREATE INDEX idx_audit_logs_user_id ON audit_logs (user_id);
CREATE INDEX idx_audit_logs_resource ON audit_logs (resource);

-- Refresh tokens are opaque random strings; only their SHA-256 is stored.
-- subject_type is 'user' (tenant_id set) or 'company_admin' (tenant_id NULL).
CREATE TABLE refresh_tokens (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    subject_type   TEXT NOT NULL CHECK (subject_type IN ('user', 'company_admin')),
    subject_id     UUID NOT NULL,
    tenant_id      UUID REFERENCES tenants (id),
    token_hash     TEXT NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    revoked_at     TIMESTAMPTZ,
    replaced_by_id UUID,
    user_agent     TEXT NOT NULL DEFAULT '',
    ip_address     TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX ux_refresh_tokens_hash ON refresh_tokens (token_hash);
CREATE INDEX idx_refresh_tokens_subject ON refresh_tokens (subject_type, subject_id) WHERE revoked_at IS NULL;

CREATE TABLE password_reset_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    tenant_id  UUID NOT NULL REFERENCES tenants (id),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ
);
CREATE UNIQUE INDEX ux_password_reset_tokens_hash ON password_reset_tokens (token_hash);
CREATE INDEX idx_password_reset_tokens_user ON password_reset_tokens (user_id);

-- +goose Down
DROP TABLE IF EXISTS password_reset_tokens;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS user_permission_overrides;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS company_admins;
DROP TABLE IF EXISTS tenants;
-- The vector extension stays installed; dropping it would need superuser rights on most hosts.
