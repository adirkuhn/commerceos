-- +goose Up

-- An order rule can pick orders by the shop's payment methods
-- (payment_methods) besides their codes: by kind, by the account their
-- money goes to (order_invoice_rule_accounts), or every method paid at
-- checkout. Any one is enough; none picked is any. Only added: the
-- previous release still runs on this database.
ALTER TABLE order_invoice_rules
    ADD COLUMN payment_kinds TEXT[] NOT NULL DEFAULT '{}'
        CHECK (payment_kinds <@ ARRAY['card_online', 'cash', 'bank_transfer', 'pay_later', 'voucher']::text[]),
    ADD COLUMN paid_at_checkout BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE order_invoice_rule_accounts (
    tenant_id  UUID NOT NULL,
    rule_id    UUID NOT NULL REFERENCES order_invoice_rules (id) ON DELETE CASCADE,
    account_id UUID NOT NULL,
    PRIMARY KEY (rule_id, account_id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX order_invoice_rule_accounts_account_idx ON order_invoice_rule_accounts (tenant_id, account_id);
ALTER TABLE order_invoice_rule_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_invoice_rule_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON order_invoice_rule_accounts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE order_invoice_rule_accounts;
ALTER TABLE order_invoice_rules DROP COLUMN paid_at_checkout, DROP COLUMN payment_kinds;
