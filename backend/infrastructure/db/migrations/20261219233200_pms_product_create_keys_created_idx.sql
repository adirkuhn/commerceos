-- +goose NO TRANSACTION
-- +goose Up
-- Forgetting a tenant's keys older than a day (#239).
CREATE INDEX CONCURRENTLY IF NOT EXISTS pms_product_create_keys_created_idx
    ON pms_product_create_keys (tenant_id, created_at);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS pms_product_create_keys_created_idx;
