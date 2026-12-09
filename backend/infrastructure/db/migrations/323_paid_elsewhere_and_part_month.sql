-- +goose Up

-- A payment that did not pass the bank -- paid from a lease or a loan, a
-- difference written off -- names the account it was booked on; it posts
-- against that account instead of waiting on the suspense account for its
-- bank transaction. A payment matched with a bank transaction has none:
-- the transaction posts it.
ALTER TABLE invoice_payments
    ADD COLUMN ledger_account_id UUID,
    ADD CONSTRAINT invoice_payments_ledger_account_fk FOREIGN KEY (tenant_id, ledger_account_id)
        REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT invoice_payments_paid_elsewhere_chk CHECK (ledger_account_id IS NULL OR bank_transaction_id IS NULL);
ALTER TABLE incoming_document_payments
    ADD COLUMN ledger_account_id UUID,
    ADD CONSTRAINT incoming_document_payments_ledger_account_fk FOREIGN KEY (tenant_id, ledger_account_id)
        REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT incoming_document_payments_paid_elsewhere_chk CHECK (ledger_account_id IS NULL OR bank_transaction_id IS NULL);
-- Deleting an account looks for payments booked on it.
CREATE INDEX invoice_payments_ledger_account_idx ON invoice_payments (ledger_account_id) WHERE ledger_account_id IS NOT NULL;
CREATE INDEX incoming_document_payments_ledger_account_idx ON incoming_document_payments (ledger_account_id)
    WHERE ledger_account_id IS NOT NULL;

-- An asset may write off only the days it was had in the month it was
-- bought (as Moneybird does); the rest goes in one month more at the end.
ALTER TABLE fixed_assets ADD COLUMN prorate_first_month BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fixed_assets DROP COLUMN prorate_first_month;
DROP INDEX incoming_document_payments_ledger_account_idx;
DROP INDEX invoice_payments_ledger_account_idx;
ALTER TABLE incoming_document_payments DROP COLUMN ledger_account_id;
ALTER TABLE invoice_payments DROP COLUMN ledger_account_id;
