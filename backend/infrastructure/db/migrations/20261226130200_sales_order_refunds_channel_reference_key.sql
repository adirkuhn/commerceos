-- +goose NO TRANSACTION
-- +goose Up

-- A route's refund is linked to one CommerceOS refund at most (#295):
-- matching one that is linked already is refused. References are unique
-- within a route's key (a route that serves several shops qualifies them).
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS sales_order_refunds_channel_reference_key
    ON sales_order_refunds (tenant_id, route, channel_refund_reference) WHERE channel_refund_reference <> '';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_order_refunds_channel_reference_key;
