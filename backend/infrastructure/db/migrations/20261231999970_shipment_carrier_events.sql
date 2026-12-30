-- +goose Up

-- #407: the carrier's own events per shipment (MyParcel tracktrace
-- `history` plus the current event), stored once each: the same code at
-- the same time is the same event read again.
CREATE TABLE shipment_carrier_events (
    tenant_id   UUID        NOT NULL,
    shipment_id UUID        NOT NULL REFERENCES shipments(id) ON DELETE CASCADE,
    code        TEXT        NOT NULL CHECK (code <> ''),
    status      INT         NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    place       TEXT        NOT NULL DEFAULT '',
    occurred_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (shipment_id, code, occurred_at)
);

ALTER TABLE shipment_carrier_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE shipment_carrier_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON shipment_carrier_events
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The pickup point a parcel waits at (status 8, with a full address), and
-- when the carrier's events were last read, so opening a shipment asks
-- the carrier at most once in a short while.
ALTER TABLE shipments
    ADD COLUMN pickup_point_name          TEXT        NULL,
    ADD COLUMN pickup_point_street        TEXT        NULL,
    ADD COLUMN pickup_point_number        TEXT        NULL,
    ADD COLUMN pickup_point_number_suffix TEXT        NULL,
    ADD COLUMN pickup_point_postal_code   TEXT        NULL,
    ADD COLUMN pickup_point_city          TEXT        NULL,
    ADD COLUMN pickup_point_country       TEXT        NULL,
    ADD COLUMN carrier_events_read_at     TIMESTAMPTZ NULL;

-- +goose Down
ALTER TABLE shipments
    DROP COLUMN pickup_point_name,
    DROP COLUMN pickup_point_street,
    DROP COLUMN pickup_point_number,
    DROP COLUMN pickup_point_number_suffix,
    DROP COLUMN pickup_point_postal_code,
    DROP COLUMN pickup_point_city,
    DROP COLUMN pickup_point_country,
    DROP COLUMN carrier_events_read_at;
DROP TABLE shipment_carrier_events;
