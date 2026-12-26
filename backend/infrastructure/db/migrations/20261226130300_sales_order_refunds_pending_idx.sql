-- +goose NO TRANSACTION
-- +goose Up

-- The refund_dispatch job takes the pending refunds, across shops, oldest
-- first; the index holds only those.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sales_order_refunds_pending_idx
    ON sales_order_refunds (created_at, id) WHERE dispatch_state = 'pending';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_order_refunds_pending_idx;
