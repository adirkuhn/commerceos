-- +goose Up

-- Every account set here moved to payment_methods (20261216180000), which
-- kept this table, unused, for a rollback to the release before it. That
-- rollback is no longer expected (#109).
DROP TABLE order_rule_payment_accounts;

-- +goose Down
SELECT set_config('app.current_tenant', 'bypass_rls', true);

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

-- This table holds one account per code, whatever the channel: the till's
-- when it has one, else the first channel's by name. A method without an
-- account had no row here.
INSERT INTO order_rule_payment_accounts (tenant_id, payment_method, account_id)
SELECT DISTINCT ON (tenant_id, lower(code)) tenant_id, code, account_id
FROM payment_methods
WHERE account_id IS NOT NULL
ORDER BY tenant_id, lower(code), (channel = 'pos') DESC, channel;
