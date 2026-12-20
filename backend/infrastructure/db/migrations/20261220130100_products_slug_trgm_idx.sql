-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a word anywhere in the slug.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_products_slug_trgm ON products USING gin (immutable_unaccent(slug) gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_products_slug_trgm;
