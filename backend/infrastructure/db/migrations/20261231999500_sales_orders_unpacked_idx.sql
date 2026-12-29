-- +goose NO TRANSACTION
-- +goose Up

-- The picking and packing queues look only at orders not packed yet: a
-- handful among every order a shop ever had (13k on the first shop, 3 of
-- them unpacked and open). Without it each queue count read the whole
-- table. Partial, so it stays as small as the queue.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sales_orders_unpacked_idx
    ON sales_orders (tenant_id, status)
    WHERE packed = false;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sales_orders_unpacked_idx;
