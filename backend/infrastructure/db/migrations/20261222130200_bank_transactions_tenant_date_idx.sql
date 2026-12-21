-- +goose NO TRANSACTION
-- +goose Up

-- A document's payment search (#269) lists the transactions of every
-- account of the shop, newest first, a page at a time.
CREATE INDEX CONCURRENTLY IF NOT EXISTS bank_transactions_tenant_date_idx ON bank_transactions (tenant_id, booking_date DESC, created_at DESC);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS bank_transactions_tenant_date_idx;
