-- +goose Up

-- Per shop and refund route (#295, part 2): whether a new refund on the
-- route is sent by the refund_dispatch job (automatic) or waits for staff
-- (by hand). A route without a row takes its default (domain/oms
-- refund_auto_settings.go: stripe and revolut on, woocommerce off), so
-- this migration changes nothing for any shop.
CREATE TABLE sales_order_refund_settings (
    tenant_id  UUID        NOT NULL,
    route      TEXT        NOT NULL CHECK (route IN ('woocommerce', 'stripe', 'revolut')),
    automatic  BOOLEAN     NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, route)
);

ALTER TABLE sales_order_refund_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE sales_order_refund_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sales_order_refund_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE sales_order_refund_settings;
