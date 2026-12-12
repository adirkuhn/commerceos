-- +goose Up

-- The shop's route planner (OpenRouteService) API key for planning
-- delivery routes (domain/deliveries.RoutingKeyRepository), encrypted with
-- INTEGRATIONS_ENCRYPTION_SECRET. One row per tenant; no row means no
-- planner: stops stay in time-slot order.
CREATE TABLE delivery_routing (
    tenant_id         UUID        PRIMARY KEY,
    api_key_encrypted TEXT        NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE delivery_routing ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_routing FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_routing
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE delivery_routing;
