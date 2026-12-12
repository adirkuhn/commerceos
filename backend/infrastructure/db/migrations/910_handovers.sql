-- +goose Up

-- Packed orders handed over to whoever takes them out of the warehouse
-- (domain/shipping.Handover): a courier of the shop (courier_id) or a
-- carrier's driver (carrier, a built-in carrier key), never both.
-- courier_id has no foreign key on purpose: a handover is history, and a
-- courier with no assignments left may still be deleted
-- (application/deliveries CouriersUseCase.Delete).
CREATE TABLE handovers (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    courier_id UUID,
    carrier    TEXT,
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT handovers_one_handler CHECK (num_nonnulls(courier_id, carrier) = 1)
);

CREATE INDEX handovers_tenant_created_idx ON handovers (tenant_id, created_at DESC);

-- One row per package (active label) handed over, with what the printed
-- list shows. A label goes out once: the unique index refuses a second
-- handover of the same shipment.
CREATE TABLE handover_items (
    tenant_id      UUID NOT NULL,
    handover_id    UUID NOT NULL REFERENCES handovers(id) ON DELETE CASCADE,
    shipment_id    UUID NOT NULL REFERENCES shipments(id) ON DELETE CASCADE,
    sales_order_id UUID NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    position       INT  NOT NULL,
    order_number   TEXT NOT NULL DEFAULT '',
    barcode        TEXT NOT NULL DEFAULT '',
    recipient_name TEXT NOT NULL DEFAULT '',
    postal_code    TEXT NOT NULL DEFAULT '',
    city           TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (handover_id, shipment_id)
);

CREATE UNIQUE INDEX uq_handover_items_shipment ON handover_items (tenant_id, shipment_id);
CREATE INDEX handover_items_sales_order_idx ON handover_items (sales_order_id);

ALTER TABLE handovers ENABLE ROW LEVEL SECURITY;
ALTER TABLE handovers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON handovers
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE handover_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE handover_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON handover_items
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE handover_items;
DROP TABLE handovers;
