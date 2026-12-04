-- +goose Up

-- Live bank connections (domain/banking): a consent the shop gave at its
-- bank through Enable Banking (PSD2), or a Revolut Business read-only API
-- key. Both are off until the shop switches them on in its settings
-- (bank_connection_settings, migration 292). The key is sealed (internal/crypto); a
-- consent being given is found again by the hash of its state, never the
-- state itself. How a connection stands is worked out from these fields.
CREATE TABLE bank_connections (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    provider          TEXT        NOT NULL CHECK (provider IN ('enablebanking', 'revolut')),
    bank_name         TEXT        NOT NULL CHECK (btrim(bank_name) <> '' AND char_length(bank_name) <= 160),
    country           TEXT        NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    session_id        TEXT        NOT NULL DEFAULT '',
    key_encrypted     TEXT        NOT NULL DEFAULT '',
    state_hash        TEXT        NOT NULL DEFAULT '',
    valid_until       TIMESTAMPTZ,
    last_synced_at    TIMESTAMPTZ,
    last_error_code   TEXT        NOT NULL DEFAULT '',
    failures          INTEGER     NOT NULL DEFAULT 0 CHECK (failures >= 0),
    next_attempt_at   TIMESTAMPTZ,
    expiry_warned_at  TIMESTAMPTZ,
    created_by        UUID,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    CHECK ((provider = 'revolut') = (key_encrypted <> '')),
    CHECK (provider = 'enablebanking' OR (session_id = '' AND state_hash = '' AND valid_until IS NULL)),
    CHECK (provider = 'revolut' OR country <> '')
);

CREATE UNIQUE INDEX bank_connections_state_idx ON bank_connections (tenant_id, state_hash) WHERE state_hash <> '';

-- The shop's accounts a connection reads; an account is read through one
-- connection at most.
CREATE TABLE bank_connection_accounts (
    tenant_id     UUID        NOT NULL,
    connection_id UUID        NOT NULL,
    account_id    UUID        NOT NULL,
    external_id   TEXT        NOT NULL CHECK (external_id <> '' AND char_length(external_id) <= 200),
    synced_at     TIMESTAMPTZ,
    PRIMARY KEY (connection_id, external_id),
    UNIQUE (account_id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES bank_connections (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);

-- What a connection fetched is stored as an import too, so it is counted
-- and its new transactions can be told apart.
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api'));

ALTER TABLE bank_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_connections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_connections
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bank_connection_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_connection_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_connection_accounts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Hourly: each connection is read once a day, and a consent ending within
-- a week is warned about. The job does nothing while connections are off.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('bank_sync', TRUE, 60)
    ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'bank_sync';
DELETE FROM bank_transactions WHERE import_id IN (SELECT id FROM bank_imports WHERE format = 'api');
DELETE FROM bank_imports WHERE format = 'api';
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check CHECK (format IN ('camt', 'mt940', 'revolut', 'csv'));
DROP TABLE bank_connection_accounts;
DROP TABLE bank_connections;
