-- +goose Up

-- The tenant's own-delivery configuration (domain/deliveries.Settings):
-- the shipping methods it delivers itself (never a carrier label) and the
-- product categories marked cold chain on the delivery list. One row per
-- tenant; no row means nothing configured.
CREATE TABLE delivery_settings (
    tenant_id               UUID        PRIMARY KEY,
    own_delivery_methods    TEXT[]      NOT NULL DEFAULT '{}',
    cold_chain_category_ids TEXT[]      NOT NULL DEFAULT '{}',
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE delivery_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE delivery_settings;
