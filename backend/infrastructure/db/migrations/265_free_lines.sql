-- +goose Up

-- Free lines: billed, but no product. A quote line without a SKU has its
-- own description and VAT code; a sales order's free line is never
-- stocked, picked or matched to a SKU (an order line without a SKU that
-- is not free is still an unmatched channel item).
ALTER TABLE quote_lines DROP CONSTRAINT quote_lines_pkey;
ALTER TABLE quote_lines ALTER COLUMN product_id DROP NOT NULL;
ALTER TABLE quote_lines ALTER COLUMN sku_id DROP NOT NULL;
ALTER TABLE quote_lines ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE quote_lines ADD COLUMN vat_code_id UUID REFERENCES vat_codes (id) ON DELETE RESTRICT;
ALTER TABLE quote_lines ADD PRIMARY KEY (quote_id, position);
ALTER TABLE quote_lines ADD CONSTRAINT quote_lines_product_or_free CHECK (
    (sku_id IS NOT NULL AND product_id IS NOT NULL AND vat_code_id IS NULL)
    OR (sku_id IS NULL AND product_id IS NULL AND btrim(description) <> '' AND vat_code_id IS NOT NULL));
-- A product is on a quote once.
CREATE UNIQUE INDEX quote_lines_quote_sku_idx ON quote_lines (quote_id, sku_id) WHERE sku_id IS NOT NULL;

ALTER TABLE sales_order_line_items ADD COLUMN free_line BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_free_has_no_sku CHECK (NOT free_line OR sku_id IS NULL);

-- +goose Down
ALTER TABLE sales_order_line_items DROP CONSTRAINT sales_order_line_items_free_has_no_sku;
ALTER TABLE sales_order_line_items DROP COLUMN free_line;
DROP INDEX quote_lines_quote_sku_idx;
ALTER TABLE quote_lines DROP CONSTRAINT quote_lines_product_or_free;
SELECT set_config('app.current_tenant', 'bypass_rls', true);
DELETE FROM quote_lines WHERE sku_id IS NULL;
ALTER TABLE quote_lines DROP CONSTRAINT quote_lines_pkey;
ALTER TABLE quote_lines DROP COLUMN vat_code_id;
ALTER TABLE quote_lines DROP COLUMN description;
ALTER TABLE quote_lines ALTER COLUMN sku_id SET NOT NULL;
ALTER TABLE quote_lines ALTER COLUMN product_id SET NOT NULL;
ALTER TABLE quote_lines ADD PRIMARY KEY (quote_id, sku_id);
