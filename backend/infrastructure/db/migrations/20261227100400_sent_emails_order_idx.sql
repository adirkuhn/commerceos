-- +goose NO TRANSACTION
-- +goose Up

-- The messages sent about an order, newest first (order page).
CREATE INDEX CONCURRENTLY IF NOT EXISTS sent_emails_order_idx
    ON sent_emails (tenant_id, sales_order_id, created_at DESC) WHERE sales_order_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sent_emails_order_idx;
