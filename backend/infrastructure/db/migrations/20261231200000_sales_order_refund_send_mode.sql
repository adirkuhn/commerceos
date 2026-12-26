-- +goose Up

-- How staff chose to send one refund waiting by hand to its channel
-- (WooCommerce): 'gateway' (the gateway pays the customer back) or
-- 'record' (WooCommerce only records it; staff pay the customer). NULL:
-- staff did not choose, the payment method's setting decides. The
-- refund_dispatch job uses the choice for that refund over the setting
-- and its age limit, and still reads the shop's refunds before sending.
--
-- Nullable, without a default: adding it rewrites nothing, and the
-- previous release neither reads nor writes it. The check is added NOT
-- VALID (validated by the next migration) so it does not scan the table
-- under this lock.
ALTER TABLE sales_order_refunds ADD COLUMN send_mode TEXT;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_send_mode_check CHECK (send_mode IN ('gateway', 'record')) NOT VALID;

-- +goose Down
ALTER TABLE sales_order_refunds DROP CONSTRAINT IF EXISTS sales_order_refunds_send_mode_check;
ALTER TABLE sales_order_refunds DROP COLUMN IF EXISTS send_mode;
