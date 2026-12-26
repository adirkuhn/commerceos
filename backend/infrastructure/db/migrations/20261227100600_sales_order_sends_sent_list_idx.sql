-- +goose NO TRANSACTION
-- +goose Up

-- The Sent list: a shop's order confirmation emails, newest first by when they went, failed, started or are planned for.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sales_order_sends_sent_list_idx
    ON sales_order_sends (tenant_id, (COALESCE(sent_at, failed_at, claimed_at, scheduled_for)) DESC, id DESC)
    WHERE method = 'email' AND cancelled_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_order_sends_sent_list_idx;
