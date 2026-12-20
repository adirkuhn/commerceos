-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a code anywhere in a barcode.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_skus_barcode_trgm ON skus USING gin (barcode gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_skus_barcode_trgm;
