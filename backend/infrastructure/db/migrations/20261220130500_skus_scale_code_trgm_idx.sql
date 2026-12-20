-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a code anywhere in a scale code.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_skus_scale_code_trgm ON skus USING gin (scale_code gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_skus_scale_code_trgm;
