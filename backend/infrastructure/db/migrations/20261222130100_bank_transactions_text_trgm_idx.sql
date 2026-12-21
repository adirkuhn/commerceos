-- +goose NO TRANSACTION
-- +goose Up

-- A document's payment search (#269): a number or words anywhere in a
-- transaction's text (bank_transaction_text, read by bank_transaction_text_ids).
CREATE INDEX CONCURRENTLY IF NOT EXISTS bank_transactions_text_trgm_idx ON bank_transactions
    USING gin (public.bank_transaction_text(counterparty_name, counterparty_iban, description, bank_reference) gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS bank_transactions_text_trgm_idx;
