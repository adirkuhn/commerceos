-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a code anywhere in a barcode alias.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_barcode_aliases_code_trgm ON barcode_aliases USING gin (code gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_barcode_aliases_code_trgm;
