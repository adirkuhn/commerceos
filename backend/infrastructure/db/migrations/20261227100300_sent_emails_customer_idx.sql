-- +goose NO TRANSACTION
-- +goose Up

-- The messages sent to a customer, newest first (customer page, export, erasure).
CREATE INDEX CONCURRENTLY IF NOT EXISTS sent_emails_customer_idx
    ON sent_emails (tenant_id, customer_id, created_at DESC) WHERE customer_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sent_emails_customer_idx;
