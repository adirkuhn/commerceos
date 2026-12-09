-- +goose Up

-- An order's booked own delivery (see domain/oms.LocalDelivery): the day,
-- the time range and when the customer confirmed someone will be home.
-- NULL / '' for every carrier-shipped order. sales_orders is already
-- tenant-scoped with RLS, so no new policy is needed.
ALTER TABLE sales_orders
    ADD COLUMN delivery_date DATE,
    ADD COLUMN delivery_slot_start VARCHAR(5) NOT NULL DEFAULT '',
    ADD COLUMN delivery_slot_end VARCHAR(5) NOT NULL DEFAULT '',
    ADD COLUMN delivery_presence_confirmed_at TIMESTAMPTZ;

-- The deliveries-per-day list and the orders list's delivery date filter.
CREATE INDEX idx_sales_orders_delivery_date
    ON sales_orders (tenant_id, delivery_date)
    WHERE delivery_date IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_sales_orders_delivery_date;
ALTER TABLE sales_orders
    DROP COLUMN delivery_presence_confirmed_at,
    DROP COLUMN delivery_slot_end,
    DROP COLUMN delivery_slot_start,
    DROP COLUMN delivery_date;
