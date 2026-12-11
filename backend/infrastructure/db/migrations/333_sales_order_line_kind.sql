-- +goose Up

-- An order line is goods (a product, a free line) or a charge on the
-- order (shipping, a fee): each has its own VAT code, so an order's VAT is
-- the sum of its lines'. kind replaces free_line. Shipping and fees still
-- sit on sales_orders too, until every older order has its charge lines
-- (the backfill); a later release drops those columns.
ALTER TABLE sales_order_line_items ADD COLUMN kind TEXT NOT NULL DEFAULT 'product';
SELECT set_config('app.current_tenant', 'bypass_rls', true);
UPDATE sales_order_line_items SET kind = 'free' WHERE free_line;
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_kind_check
    CHECK (kind IN ('product', 'free', 'shipping', 'fee'));
-- Only a product line names a SKU.
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_only_products_have_sku
    CHECK (kind = 'product' OR sku_id IS NULL);
-- A charge is one of it.
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_charge_is_one
    CHECK (kind IN ('product', 'free') OR quantity = 1);
ALTER TABLE sales_order_line_items DROP CONSTRAINT sales_order_line_items_free_has_no_sku;
ALTER TABLE sales_order_line_items DROP COLUMN free_line;
-- An order's charges, and the orders that have any (the backfill skips them).
CREATE INDEX sales_order_line_items_charges_idx ON sales_order_line_items (sales_order_id)
    WHERE kind IN ('shipping', 'fee');

-- +goose Down
DROP INDEX sales_order_line_items_charges_idx;
ALTER TABLE sales_order_line_items ADD COLUMN free_line BOOLEAN NOT NULL DEFAULT FALSE;
SELECT set_config('app.current_tenant', 'bypass_rls', true);
UPDATE sales_order_line_items SET free_line = TRUE WHERE kind = 'free';
-- Shipping and fees are on sales_orders still.
DELETE FROM sales_order_line_items WHERE kind IN ('shipping', 'fee');
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_free_has_no_sku CHECK (NOT free_line OR sku_id IS NULL);
ALTER TABLE sales_order_line_items DROP CONSTRAINT sales_order_line_items_charge_is_one;
ALTER TABLE sales_order_line_items DROP CONSTRAINT sales_order_line_items_only_products_have_sku;
ALTER TABLE sales_order_line_items DROP CONSTRAINT sales_order_line_items_kind_check;
ALTER TABLE sales_order_line_items DROP COLUMN kind;
