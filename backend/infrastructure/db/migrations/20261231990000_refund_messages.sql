-- +goose Up
-- #342: a shop chooses whether its WooCommerce orders get CommerceOS's
-- refund messages too (off: WooCommerce emails its own refunds). Bol tells
-- its customers itself, always.
ALTER TABLE message_tracking_settings ADD COLUMN woocommerce_refunds BOOLEAN NOT NULL DEFAULT false;

-- The refund rules a shop got and never changed leave out the orders whose
-- channel tells the customer itself (channel_tells_refund) instead of every
-- WooCommerce and Bol order: the same orders until the shop switches
-- WooCommerce on. A rule the shop changed is left as it is.
UPDATE automation_rules r SET
    conditions = '[{"field":"channel_tells_refund","operator":"eq","value":false}]'::jsonb,
    updated_at = now()
FROM message_templates t
WHERE t.id = r.template_id AND t.default_key IN ('refund_issued', 'refund_review')
  AND r.trigger_subject IN ('payments.refund.issued', 'payments.refund.manual_review_required')
  AND r.conditions = '[{"field":"order_source","operator":"neq","value":"woocommerce"},{"field":"order_source","operator":"neq","value":"bol"}]'::jsonb;

-- +goose Down
UPDATE automation_rules r SET
    conditions = '[{"field":"order_source","operator":"neq","value":"woocommerce"},{"field":"order_source","operator":"neq","value":"bol"}]'::jsonb,
    updated_at = now()
FROM message_templates t
WHERE t.id = r.template_id AND t.default_key IN ('refund_issued', 'refund_review')
  AND r.conditions = '[{"field":"channel_tells_refund","operator":"eq","value":false}]'::jsonb;
ALTER TABLE message_tracking_settings DROP COLUMN woocommerce_refunds;
