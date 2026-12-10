-- +goose Up

-- The shop's own carriers (domain/shipping.CustomCarrier), next to the
-- built-in ones that live in code. A mapping refers to one by its id.
CREATE TABLE shipping_carriers (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX uq_shipping_carriers_tenant_name ON shipping_carriers (tenant_id, LOWER(name));

-- How orders with a shop shipping method are shipped
-- (domain/shipping.MethodMapping): the carrier (a built-in key or a
-- shipping_carriers id) and the providers in order of preference (a
-- connection id or 'internal').
CREATE TABLE shipping_method_mappings (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL,
    shipping_method TEXT        NOT NULL,
    carrier         TEXT        NOT NULL,
    providers       TEXT[]      NOT NULL CHECK (cardinality(providers) > 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, shipping_method)
);
CREATE INDEX idx_shipping_method_mappings_carrier ON shipping_method_mappings (tenant_id, carrier);

-- Providers the shop turned off (connection ids or 'internal'): kept, but
-- never suggested or offered in packing.
ALTER TABLE shipping_preferences ADD COLUMN disabled_providers TEXT[] NOT NULL DEFAULT '{}';

ALTER TABLE shipping_carriers ENABLE ROW LEVEL SECURITY;
ALTER TABLE shipping_carriers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON shipping_carriers
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE shipping_method_mappings ENABLE ROW LEVEL SECURITY;
ALTER TABLE shipping_method_mappings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON shipping_method_mappings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Own delivery moves to mappings: every method a shop delivered itself
-- becomes a mapping to the Own carrier through the internal provider.
-- delivery_settings.own_delivery_methods stays (unused) so a rollback
-- still finds it.
INSERT INTO shipping_method_mappings (tenant_id, shipping_method, carrier, providers)
SELECT DISTINCT s.tenant_id, m.method, 'own', ARRAY['internal']
FROM delivery_settings s
CROSS JOIN LATERAL unnest(s.own_delivery_methods) AS m(method)
WHERE btrim(m.method) <> ''
ON CONFLICT (tenant_id, shipping_method) DO NOTHING;

-- +goose Down
ALTER TABLE shipping_preferences DROP COLUMN disabled_providers;
DROP TABLE shipping_method_mappings;
DROP TABLE shipping_carriers;
