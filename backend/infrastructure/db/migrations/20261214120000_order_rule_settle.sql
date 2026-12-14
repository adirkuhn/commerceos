-- +goose Up

-- An order rule that issues can also settle (domain/workflows OrderRule):
-- a paid order's payment is recorded on its invoice, booked on the
-- financial account of its payment method (order_rule_payment_accounts).
ALTER TABLE order_invoice_rules ADD COLUMN settle BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT order_invoice_rules_settle_issued CHECK (NOT settle OR action = 'issue');

-- The shop's settings for every order rule (domain/workflows
-- RuleSettings): who an invoice for a sale without a customer or billing
-- name is addressed to ('' is the standard name in the invoice's
-- language).
CREATE TABLE order_rule_settings (
    tenant_id    UUID        PRIMARY KEY,
    walk_in_name TEXT        NOT NULL DEFAULT '' CHECK (char_length(walk_in_name) <= 100),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE order_rule_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_rule_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON order_rule_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The financial account each payment method (as orders store it, any
-- case) is paid into. The account's mapping goes with it.
CREATE TABLE order_rule_payment_accounts (
    tenant_id      UUID NOT NULL,
    payment_method TEXT NOT NULL CHECK (btrim(payment_method) <> '' AND char_length(payment_method) <= 100),
    account_id     UUID NOT NULL,
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX order_rule_payment_accounts_method_idx ON order_rule_payment_accounts (tenant_id, lower(payment_method));
CREATE INDEX order_rule_payment_accounts_account_idx ON order_rule_payment_accounts (tenant_id, account_id);
ALTER TABLE order_rule_payment_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_rule_payment_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON order_rule_payment_accounts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE order_rule_payment_accounts;
DROP TABLE order_rule_settings;
ALTER TABLE order_invoice_rules DROP CONSTRAINT order_invoice_rules_settle_issued, DROP COLUMN settle;
