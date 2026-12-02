-- +goose Up

-- Numbered 900, not 255: master's next number (255) is already taken on the
-- feat/booking branch, which runs 255 onwards. Fixes made on master
-- while that branch is open take 900 and up, so both lines apply cleanly.

-- What one variant of a product sends to one Bol connection differently
-- from the product's own Bol settings (bol_product_overrides): its EAN,
-- title, price and offer reference. No row, or a NULL field, follows the
-- product. The product is the variant's, so it is not stored again here.
CREATE TABLE bol_variant_overrides (
    id                       UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id                UUID        NOT NULL,
    variant_id               UUID        NOT NULL REFERENCES variants(id) ON DELETE CASCADE,
    connection_id            UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    ean_override             TEXT,
    name_override            TEXT,
    custom_price_minor_units BIGINT,
    reference_override       TEXT,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT bol_variant_overrides_price_check CHECK (custom_price_minor_units IS NULL OR custom_price_minor_units > 0),
    CONSTRAINT bol_variant_overrides_reference_check CHECK (reference_override IS NULL OR char_length(reference_override) <= 100),
    CONSTRAINT bol_variant_overrides_not_empty CHECK (
        ean_override IS NOT NULL OR name_override IS NOT NULL OR custom_price_minor_units IS NOT NULL OR reference_override IS NOT NULL),
    UNIQUE (variant_id, connection_id)
);

CREATE INDEX bol_variant_overrides_tenant_id_idx ON bol_variant_overrides (tenant_id);
CREATE INDEX bol_variant_overrides_connection_id_idx ON bol_variant_overrides (connection_id);

ALTER TABLE bol_variant_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE bol_variant_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bol_variant_overrides
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE bol_variant_overrides;
