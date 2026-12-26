-- +goose NO TRANSACTION
-- +goose Up

-- The refunds due to be read again (refund_dispatch, every minute, across
-- shops): only those not read again yet, so the index stays small.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sales_order_refunds_recheck_due_idx
    ON sales_order_refunds (recheck_due_at)
    WHERE recheck_due_at IS NOT NULL AND rechecked_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_order_refunds_recheck_due_idx;
