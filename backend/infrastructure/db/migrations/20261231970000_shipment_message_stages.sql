-- +goose Up
-- #343: which points of its journey each shipment's customer was told
-- about -- one message per shipment and stage, and none for a stage that
-- comes before one already told.
CREATE TABLE shipment_message_stages (
    tenant_id   UUID        NOT NULL,
    shipment_id UUID        NOT NULL REFERENCES shipments(id) ON DELETE CASCADE,
    stage       TEXT        NOT NULL
                            CHECK (stage IN ('label_created', 'with_carrier', 'out_for_delivery', 'pickup_ready', 'delivered', 'problem')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (shipment_id, stage)
);

ALTER TABLE shipment_message_stages ENABLE ROW LEVEL SECURITY;
ALTER TABLE shipment_message_stages FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON shipment_message_stages
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Shipments already on their way count their current stage as told, so a
-- repeated webhook for them sends nothing new (domain/shipping.stageByCode).
INSERT INTO shipment_message_stages (tenant_id, shipment_id, stage)
SELECT tenant_id, id, CASE
        WHEN status IN (1, 2) THEN 'label_created'
        WHEN status IN (3, 4, 6) THEN 'with_carrier'
        WHEN status = 5 THEN 'out_for_delivery'
        WHEN status IN (8, 19) THEN 'pickup_ready'
        WHEN status IN (7, 9) THEN 'delivered'
        ELSE 'problem' END
FROM shipments
WHERE status IN (1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 19);

-- +goose Down
DROP TABLE shipment_message_stages;
