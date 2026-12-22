-- +goose NO TRANSACTION
-- +goose Up

-- A document's payment search (#269): the transactions of its open
-- amount, or within an amount range.
CREATE INDEX CONCURRENTLY IF NOT EXISTS bank_transactions_tenant_amount_idx ON bank_transactions (tenant_id, amount_minor);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS bank_transactions_tenant_amount_idx;
