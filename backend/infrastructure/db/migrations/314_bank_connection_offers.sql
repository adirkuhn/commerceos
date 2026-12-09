-- +goose Up

-- The accounts a bank gave access to that the shop has not chosen from
-- yet. After a consent (or a Revolut key) the shop picks which to read;
-- the offer is then forgotten, and the ones left out are not read.
CREATE TABLE bank_connection_offers (
    tenant_id     UUID NOT NULL,
    connection_id UUID NOT NULL,
    external_id   TEXT NOT NULL CHECK (external_id <> '' AND char_length(external_id) <= 200),
    name          TEXT NOT NULL DEFAULT '' CHECK (char_length(name) <= 200),
    iban          TEXT NOT NULL DEFAULT '' CHECK (char_length(iban) <= 34),
    currency      TEXT NOT NULL DEFAULT '' CHECK (currency = '' OR currency ~ '^[A-Z]{3}$'),
    PRIMARY KEY (connection_id, external_id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES bank_connections (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE bank_connection_offers ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_connection_offers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_connection_offers
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- How many days a consent that was never given at the bank, or that
-- ended, stays before the hourly bank job clears it away.
ALTER TABLE bank_connection_settings
    ADD COLUMN cleanup_after_days INTEGER NOT NULL DEFAULT 30 CHECK (cleanup_after_days BETWEEN 1 AND 365);

-- +goose Down
ALTER TABLE bank_connection_settings DROP COLUMN cleanup_after_days;
DROP TABLE bank_connection_offers;
