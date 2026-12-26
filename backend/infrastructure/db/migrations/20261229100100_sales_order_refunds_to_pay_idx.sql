-- +goose NO TRANSACTION
-- +goose Up
-- The Refunds to pay list (#295, part 2): open refunds of a shop, newest first.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sales_order_refunds_to_pay_idx
    ON sales_order_refunds (tenant_id, created_at DESC) WHERE state = 'open';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_order_refunds_to_pay_idx;
