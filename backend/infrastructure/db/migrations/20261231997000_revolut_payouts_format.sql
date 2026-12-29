-- +goose Up
-- #329: Revolut's merchant reconciliation statement is read as a payout
-- report of its own (revolut_payouts), without a CSV mapping.
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check
    CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api', 'stripe_payouts', 'payouts_csv', 'revolut_payouts'));

-- +goose Down
DELETE FROM bank_transactions WHERE import_id IN (SELECT id FROM bank_imports WHERE format = 'revolut_payouts');
DELETE FROM bank_imports WHERE format = 'revolut_payouts';
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check
    CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api', 'stripe_payouts', 'payouts_csv'));
