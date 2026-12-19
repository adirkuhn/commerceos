-- +goose NO TRANSACTION
-- +goose Up
-- A key is unique per tenant and user (#239).
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS pms_product_create_keys_scope_idx
    ON pms_product_create_keys (tenant_id, user_id, idempotency_key) NULLS NOT DISTINCT;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS pms_product_create_keys_scope_idx;
