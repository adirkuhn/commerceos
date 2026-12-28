-- +goose Up
-- #343: the parcel messages, one per shipment stage. A shop chooses
-- whether its WooCommerce orders get them too (off: WooCommerce usually
-- emails its own customers).
CREATE TABLE message_tracking_settings (
    tenant_id   UUID        PRIMARY KEY,
    woocommerce BOOLEAN     NOT NULL DEFAULT false,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE message_tracking_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE message_tracking_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON message_tracking_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The "Order shipped" rule a shop got and never changed moves to the new
-- stage event: once per parcel when the carrier has it, and the way each
-- customer chose (email, WhatsApp or both). WooCommerce and Bol orders stay
-- left out, as before, until the shop switches WooCommerce on. A rule the
-- shop changed is left as it is.
UPDATE automation_rules r SET
    trigger_subject = 'shipping.shipment.stage_reached',
    conditions = '[{"field":"channel_tells_customer","operator":"eq","value":false},{"field":"stage","operator":"eq","value":"with_carrier"}]'::jsonb,
    channel_override = NULL,
    updated_at = now()
FROM message_templates t
WHERE t.id = r.template_id AND t.default_key = 'order_shipped'
  AND r.trigger_subject = 'shipping.shipment.fulfillment_signal'
  AND (r.channel_override IS NULL OR r.channel_override = 'email')
  AND r.conditions = '[{"field":"order_source","operator":"neq","value":"woocommerce"},{"field":"order_source","operator":"neq","value":"bol"},{"field":"kind","operator":"eq","value":"shipment_status"},{"field":"status_code","operator":"eq","value":3}]'::jsonb;

-- +goose Down
UPDATE automation_rules r SET
    trigger_subject = 'shipping.shipment.fulfillment_signal',
    conditions = '[{"field":"order_source","operator":"neq","value":"woocommerce"},{"field":"order_source","operator":"neq","value":"bol"},{"field":"kind","operator":"eq","value":"shipment_status"},{"field":"status_code","operator":"eq","value":3}]'::jsonb,
    channel_override = 'email',
    updated_at = now()
FROM message_templates t
WHERE t.id = r.template_id AND t.default_key = 'order_shipped'
  AND r.trigger_subject = 'shipping.shipment.stage_reached'
  AND r.conditions = '[{"field":"channel_tells_customer","operator":"eq","value":false},{"field":"stage","operator":"eq","value":"with_carrier"}]'::jsonb;
DROP TABLE message_tracking_settings;
