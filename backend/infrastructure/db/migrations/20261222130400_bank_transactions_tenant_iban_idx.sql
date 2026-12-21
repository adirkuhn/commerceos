-- +goose NO TRANSACTION
-- +goose Up

-- A document's payment search (#269): the transactions from the
-- customer's or supplier's IBAN.
CREATE INDEX CONCURRENTLY IF NOT EXISTS bank_transactions_tenant_iban_idx ON bank_transactions (tenant_id, counterparty_iban)
    WHERE counterparty_iban <> '';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS bank_transactions_tenant_iban_idx;
