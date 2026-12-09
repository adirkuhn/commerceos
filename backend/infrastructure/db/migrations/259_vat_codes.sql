-- +goose Up

-- A shop's VAT codes (domain/vat): what a document line picks, reporting to
-- boxes of the VAT return. Seeded per country when Invoices is turned on.
CREATE TABLE vat_codes (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    key               TEXT        NOT NULL DEFAULT '',
    name              TEXT        NOT NULL CHECK (btrim(name) <> ''),
    kind              TEXT        NOT NULL CHECK (kind IN ('sales', 'purchase', 'journal')),
    rate_basis_points INTEGER     NOT NULL CHECK (rate_basis_points BETWEEN 0 AND 10000),
    boxes             JSONB       NOT NULL DEFAULT '[]',
    active            BOOLEAN     NOT NULL DEFAULT TRUE,
    position          INTEGER     NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- A seeded code exists once per shop, so seeding twice cannot double it.
CREATE UNIQUE INDEX vat_codes_tenant_key_idx ON vat_codes (tenant_id, key) WHERE key <> '';
CREATE INDEX vat_codes_tenant_idx ON vat_codes (tenant_id, position);

ALTER TABLE vat_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE vat_codes FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON vat_codes
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE vat_codes;
