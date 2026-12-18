-- +goose Up

-- A payment provider (Stripe, Revolut merchant) pays what it collected out
-- to the bank in payouts. Its payout report says, per payout, which
-- payments, refunds, chargebacks and fees the payout settles. Reading it
-- into the provider's account keeps each payout with its movements, so
-- the account shows per payout its gross, fees, refunds and net, and the
-- payments it contains. Totals are worked out from the lines, never
-- stored.
--
-- A payout is one per provider id on an account: reading the same report
-- again adds nothing. import_id is the reading that brought it; undoing
-- that reading removes it.
--
-- bank_transaction_id is the bank row that received the net payout (a
-- transfer from the provider account, as bank_allocations books it);
-- fee_transaction_id the row on the provider account that books the fees
-- the provider kept on the payout. Both NULL until booked.
CREATE TABLE provider_payouts (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    account_id          UUID        NOT NULL,
    import_id           UUID,
    external_id         TEXT        NOT NULL CHECK (external_id <> '' AND char_length(external_id) <= 200),
    paid_on             DATE        NOT NULL,
    bank_transaction_id UUID,
    fee_transaction_id  UUID,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    UNIQUE (account_id, external_id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, import_id) REFERENCES bank_imports (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, bank_transaction_id) REFERENCES bank_transactions (tenant_id, id) ON DELETE SET NULL (bank_transaction_id),
    FOREIGN KEY (tenant_id, fee_transaction_id) REFERENCES bank_transactions (tenant_id, id) ON DELETE SET NULL (fee_transaction_id)
);

CREATE INDEX provider_payouts_account_idx ON provider_payouts (account_id, paid_on DESC, id);
CREATE INDEX provider_payouts_import_idx ON provider_payouts (import_id) WHERE import_id IS NOT NULL;
CREATE INDEX provider_payouts_bank_transaction_idx ON provider_payouts (bank_transaction_id) WHERE bank_transaction_id IS NOT NULL;
CREATE INDEX provider_payouts_fee_transaction_idx ON provider_payouts (fee_transaction_id) WHERE fee_transaction_id IS NOT NULL;

-- One movement a payout settles. gross_minor is what it did to the
-- provider balance before fees (negative for a refund, a chargeback or a
-- fee charged on its own), fee_minor what the provider kept on it; the
-- movement adds gross - fee to the payout. payment_ref / charge_ref are
-- the provider's ids of the payment it is about, when the report has them.
--
-- invoice_payment_id is the shop's payment it was matched with (a payment
-- booked on the provider's ledger account); transaction_id the row on the
-- provider account made for a movement no payment books (a chargeback, a
-- payment not booked yet), left to match like any statement row.
CREATE TABLE provider_payout_lines (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID        NOT NULL,
    payout_id          UUID        NOT NULL,
    external_id        TEXT        NOT NULL CHECK (external_id <> '' AND char_length(external_id) <= 200),
    kind               TEXT        NOT NULL CHECK (kind IN ('charge', 'refund', 'dispute', 'fee', 'other')),
    occurred_on        DATE        NOT NULL,
    gross_minor        BIGINT      NOT NULL,
    fee_minor          BIGINT      NOT NULL DEFAULT 0,
    payment_ref        TEXT        NOT NULL DEFAULT '' CHECK (char_length(payment_ref) <= 200),
    charge_ref         TEXT        NOT NULL DEFAULT '' CHECK (char_length(charge_ref) <= 200),
    description        TEXT        NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    invoice_payment_id UUID,
    transaction_id     UUID,
    CHECK (gross_minor <> 0 OR fee_minor <> 0),
    UNIQUE (payout_id, external_id),
    FOREIGN KEY (tenant_id, payout_id) REFERENCES provider_payouts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (invoice_payment_id) REFERENCES invoice_payments (id) ON DELETE SET NULL,
    FOREIGN KEY (tenant_id, transaction_id) REFERENCES bank_transactions (tenant_id, id) ON DELETE SET NULL (transaction_id)
);

CREATE INDEX provider_payout_lines_invoice_payment_idx ON provider_payout_lines (invoice_payment_id) WHERE invoice_payment_id IS NOT NULL;
CREATE INDEX provider_payout_lines_transaction_idx ON provider_payout_lines (transaction_id) WHERE transaction_id IS NOT NULL;

ALTER TABLE provider_payouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE provider_payouts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON provider_payouts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE provider_payout_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE provider_payout_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON provider_payout_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- A payout report read into a provider account is an import of its own
-- format: Stripe's report, or a provider's CSV read with the shop's
-- mapping.
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check
    CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api', 'stripe_payouts', 'payouts_csv'));

-- A provider's own payout CSV is mapped like a bank's export, plus the
-- column naming the payout a row is settled in and the fee kept on it.
ALTER TABLE bank_csv_mappings
    ADD COLUMN payout_column INTEGER CHECK (payout_column >= 0),
    ADD COLUMN fee_column    INTEGER CHECK (fee_column >= 0);

-- +goose Down
ALTER TABLE bank_csv_mappings DROP COLUMN fee_column, DROP COLUMN payout_column;
DROP TABLE provider_payout_lines;
DROP TABLE provider_payouts;
DELETE FROM bank_transactions WHERE import_id IN (SELECT id FROM bank_imports WHERE format IN ('stripe_payouts', 'payouts_csv'));
DELETE FROM bank_imports WHERE format IN ('stripe_payouts', 'payouts_csv');
ALTER TABLE bank_imports DROP CONSTRAINT bank_imports_format_check;
ALTER TABLE bank_imports ADD CONSTRAINT bank_imports_format_check CHECK (format IN ('camt', 'mt940', 'revolut', 'csv', 'api'));
