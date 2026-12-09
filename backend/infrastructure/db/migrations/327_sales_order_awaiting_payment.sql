-- +goose Up

-- awaiting_payment: CommerceOS's own order status (not WooCommerce's): an
-- order made here that is a sale -- its stock is taken, it can be picked,
-- packed and shipped -- but is not paid yet. Marking it paid, or its
-- invoice being paid in full, moves it to processing. on-hold keeps its
-- meaning for the orders already in it.
ALTER TABLE sales_orders DROP CONSTRAINT sales_orders_status_check;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_status_check
    CHECK (status IN ('pending', 'processing', 'on-hold', 'shipped', 'completed', 'cancelled', 'refunded', 'failed', 'partially_refunded', 'awaiting_payment'));

-- +goose Down
UPDATE sales_orders SET status = 'on-hold' WHERE status = 'awaiting_payment';
ALTER TABLE sales_orders DROP CONSTRAINT sales_orders_status_check;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_status_check
    CHECK (status IN ('pending', 'processing', 'on-hold', 'shipped', 'completed', 'cancelled', 'refunded', 'failed', 'partially_refunded'));
