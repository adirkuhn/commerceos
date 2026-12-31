-- +goose Up
-- #412: Revolut's payout reports are read automatically as Merchant API
-- payout statements (revolut_payout_statements). One sync step asks for a
-- report per payout, so the pending run holds several run ids.
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check
    CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api', 'stripe_payouts', 'payouts_csv', 'revolut_payouts', 'revolut_payout_statements'));

ALTER TABLE provider_payout_syncs DROP CONSTRAINT provider_payout_syncs_pending_run_id_check;
ALTER TABLE provider_payout_syncs ADD CONSTRAINT provider_payout_syncs_pending_run_id_check
    CHECK (char_length(pending_run_id) <= 8000);

-- +goose Down
DELETE FROM bank_transactions WHERE import_id IN (SELECT id FROM bank_imports WHERE format = 'revolut_payout_statements');
DELETE FROM bank_imports WHERE format = 'revolut_payout_statements';
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check
    CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api', 'stripe_payouts', 'payouts_csv', 'revolut_payouts'));
UPDATE provider_payout_syncs SET pending_run_id = '' WHERE char_length(pending_run_id) > 200;
ALTER TABLE provider_payout_syncs DROP CONSTRAINT provider_payout_syncs_pending_run_id_check;
ALTER TABLE provider_payout_syncs ADD CONSTRAINT provider_payout_syncs_pending_run_id_check
    CHECK (char_length(pending_run_id) <= 200);
