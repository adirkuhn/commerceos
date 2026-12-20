-- +goose NO TRANSACTION
-- +goose Up

-- Product search (20261220130000_product_search_functions.sql): a word anywhere in a translated name.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_products_translation_names_trgm ON products USING gin (product_translation_names(translations) gin_trgm_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_products_translation_names_trgm;
