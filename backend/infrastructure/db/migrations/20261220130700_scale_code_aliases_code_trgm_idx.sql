-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a code anywhere in a scale code alias.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_scale_code_aliases_code_trgm ON scale_code_aliases USING gin (code gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_scale_code_aliases_code_trgm;
