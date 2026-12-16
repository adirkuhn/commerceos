-- +goose Up

-- The orders paid by one payment method, newest first: a method's count,
-- last seen and last orders on the payment methods page (domain/
-- paymentmethods), without reading every order of the shop.
CREATE INDEX sales_orders_payment_method_idx ON sales_orders (tenant_id, lower(payment_method), occurred_at DESC);
-- The orders of the last days: the payment methods used lately that have
-- no place for their money (the set-up checklist).
CREATE INDEX sales_orders_tenant_occurred_idx ON sales_orders (tenant_id, occurred_at);

-- +goose Down
DROP INDEX sales_orders_tenant_occurred_idx;
DROP INDEX sales_orders_payment_method_idx;
