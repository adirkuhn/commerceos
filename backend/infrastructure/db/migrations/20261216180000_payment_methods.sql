-- +goose Up

-- The shop's payment methods (domain/paymentmethods): each code orders of
-- a channel carry (any case), with the name the shop gives it, its kind,
-- and where its money goes -- a financial account, or nowhere yet because
-- it is not paid at checkout (bank transfer, cash on delivery). How many
-- orders use a method and when it was last seen are read from the orders,
-- never stored. A code means a different thing per channel ("Card" at the
-- till is the card terminal), so the channel is part of the key.
CREATE TABLE payment_methods (
    tenant_id            UUID        NOT NULL,
    channel              TEXT        NOT NULL CHECK (channel ~ '^[a-z_]{1,30}$'),
    code                 TEXT        NOT NULL CHECK (btrim(code) <> '' AND char_length(code) <= 100),
    name                 TEXT        NOT NULL DEFAULT '' CHECK (char_length(name) <= 100),
    kind                 TEXT        NOT NULL DEFAULT '' CHECK (kind IN ('', 'card_online', 'cash', 'bank_transfer', 'pay_later', 'voucher')),
    account_id           UUID,
    not_paid_at_checkout BOOLEAN     NOT NULL DEFAULT FALSE,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT payment_methods_account_or_not_paid CHECK (NOT (not_paid_at_checkout AND account_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE SET NULL (account_id)
);
CREATE UNIQUE INDEX payment_methods_code_idx ON payment_methods (tenant_id, channel, lower(code));
CREATE INDEX payment_methods_account_idx ON payment_methods (tenant_id, account_id);
ALTER TABLE payment_methods ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_methods FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON payment_methods
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Each account set for a method moves over, once per channel whose orders
-- used that code, so a code used at the till and in the webshop keeps its
-- account in both. A code no order used yet goes by its name: "Card",
-- "Revolut" and "Cash" are till methods, the rest the webshop's.
INSERT INTO payment_methods (tenant_id, channel, code, account_id)
SELECT m.tenant_id, used.channel, m.payment_method, m.account_id
FROM order_rule_payment_accounts m
JOIN LATERAL (
    SELECT DISTINCT o.origin AS channel
    FROM sales_orders so
    JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
    WHERE so.tenant_id = m.tenant_id AND lower(so.payment_method) = lower(m.payment_method)
) used ON TRUE;

INSERT INTO payment_methods (tenant_id, channel, code, account_id)
SELECT m.tenant_id,
    CASE WHEN lower(m.payment_method) IN ('card', 'revolut', 'cash') THEN 'pos' ELSE 'woocommerce' END,
    m.payment_method, m.account_id
FROM order_rule_payment_accounts m
WHERE NOT EXISTS (
    SELECT 1 FROM payment_methods p
    WHERE p.tenant_id = m.tenant_id AND lower(p.code) = lower(m.payment_method));

DROP TABLE order_rule_payment_accounts;

-- +goose Down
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
-- One account per code: the till's when both channels set one.
INSERT INTO order_rule_payment_accounts (tenant_id, payment_method, account_id)
SELECT DISTINCT ON (tenant_id, lower(code)) tenant_id, code, account_id
FROM payment_methods WHERE account_id IS NOT NULL
ORDER BY tenant_id, lower(code), channel = 'pos' DESC;
DROP TABLE payment_methods;
