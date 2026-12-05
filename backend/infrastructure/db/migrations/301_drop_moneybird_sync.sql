-- +goose Up
-- The Moneybird sync (quotes as estimates, orders as external sales
-- invoices) is gone: the shop keeps its own books. Its tables go, and so
-- do its connections -- each held an encrypted Moneybird API token.
-- Importing from Moneybird is a separate, one-off job (moneybird_imports).
DROP TABLE moneybird_contacts;
DROP TABLE moneybird_documents;
DROP TABLE moneybird_settings;
DELETE FROM integration_connections WHERE provider = 'moneybird';

-- +goose Down
-- The tables come back empty; the deleted connections and their tokens
-- do not.
CREATE TABLE moneybird_settings (
    connection_id            UUID        PRIMARY KEY REFERENCES integration_connections(id) ON DELETE RESTRICT,
    tenant_id                UUID        NOT NULL,
    administration_id        TEXT        NOT NULL DEFAULT '',
    administration_name      TEXT        NOT NULL DEFAULT '',
    default_ledger_account_id TEXT       NOT NULL DEFAULT '',
    guest_contact_id         TEXT        NOT NULL DEFAULT '',
    auto_sync                BOOLEAN     NOT NULL DEFAULT FALSE,
    tax_rates                JSONB       NOT NULL DEFAULT '[]',
    payment_methods          JSONB       NOT NULL DEFAULT '[]',
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE moneybird_documents (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID        NOT NULL,
    connection_id      UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    source_type        TEXT        NOT NULL CHECK (source_type IN ('quote', 'sales_order')),
    source_id          UUID        NOT NULL,
    moneybird_id       TEXT        NOT NULL DEFAULT '',
    reference          TEXT        NOT NULL DEFAULT '',
    status             TEXT        NOT NULL CHECK (status IN ('synced', 'failed')),
    payment_registered BOOLEAN     NOT NULL DEFAULT FALSE,
    error              TEXT        NOT NULL DEFAULT '',
    synced_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, source_type, source_id)
);
CREATE TABLE moneybird_contacts (
    tenant_id            UUID        NOT NULL,
    connection_id        UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    customer_id          UUID        NOT NULL,
    moneybird_contact_id TEXT        NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, connection_id, customer_id)
);
ALTER TABLE moneybird_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE moneybird_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_documents FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_documents
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE moneybird_contacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_contacts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_contacts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
