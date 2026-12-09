-- +goose Up

-- A shop's company lookups (domain/lookups), set in Settings > Lookups by
-- an owner or admin: checking EU VAT numbers with VIES and finding Dutch
-- businesses in the KVK register. Both are off until switched on. KVK
-- needs the shop's own API key, sealed with the integrations secret
-- (internal/crypto) and never shown again; its fingerprint is worked out
-- from the key when shown.
CREATE TABLE lookup_settings (
    tenant_id          UUID        PRIMARY KEY,
    vies_enabled       BOOLEAN     NOT NULL DEFAULT FALSE,
    kvk_enabled        BOOLEAN     NOT NULL DEFAULT FALSE,
    kvk_environment    TEXT        NOT NULL DEFAULT 'production' CHECK (kvk_environment IN ('production', 'test')),
    kvk_key_encrypted  TEXT        NOT NULL DEFAULT '',
    kvk_key_set_at     TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((kvk_key_encrypted = '') = (kvk_key_set_at IS NULL))
);

ALTER TABLE lookup_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE lookup_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON lookup_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The latest VIES answer per VAT number, kept per number rather than per
-- contact: every customer, supplier or sender identity with the number
-- shares it, and the EU sales listing reads it by number. vat_number is
-- in capitals with only letters and digits, as the listing keys it. Only
-- answers are kept (VIES being down is not one); name and address are
-- what VIES registers, for a valid number whose country shares them.
CREATE TABLE vat_checks (
    tenant_id           UUID        NOT NULL,
    vat_number          TEXT        NOT NULL CHECK (vat_number ~ '^[A-Z]{2}[A-Z0-9]{2,12}$'),
    valid               BOOLEAN     NOT NULL,
    registered_name     TEXT        NOT NULL DEFAULT '' CHECK (char_length(registered_name) <= 500),
    registered_address  TEXT        NOT NULL DEFAULT '' CHECK (char_length(registered_address) <= 1000),
    checked_at          TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, vat_number),
    CHECK (valid OR (registered_name = '' AND registered_address = ''))
);

ALTER TABLE vat_checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE vat_checks FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON vat_checks
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The establishment number (vestigingsnummer) KVK gives the shop's
-- establishment; filled by a KVK lookup or typed, empty when unknown.
ALTER TABLE company_profiles
    ADD COLUMN establishment_number TEXT NOT NULL DEFAULT ''
        CHECK (establishment_number = '' OR establishment_number ~ '^[0-9]{12}$');

-- +goose Down
ALTER TABLE company_profiles DROP COLUMN establishment_number;
DROP TABLE vat_checks;
DROP TABLE lookup_settings;
