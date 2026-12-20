-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a code anywhere in a SKU code.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_skus_sku_code_trgm ON skus USING gin (sku_code gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_skus_sku_code_trgm;
