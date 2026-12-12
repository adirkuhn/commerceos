-- +goose Up

-- Where delivery addresses are on the map (domain/deliveries.PlaceCache):
-- one row per building (place_key "NL|1012LG|1": country, postcode, house
-- number), so an address is looked up in the address register only once.
CREATE TABLE delivery_places (
    tenant_id  UUID             NOT NULL,
    place_key  TEXT             NOT NULL,
    lon        DOUBLE PRECISION NOT NULL,
    lat        DOUBLE PRECISION NOT NULL,
    updated_at TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, place_key)
);

ALTER TABLE delivery_places ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_places FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_places
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE delivery_places;
