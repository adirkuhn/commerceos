-- +goose Up

-- The Idempotency-Key a product was created with (POST
-- /pms/products/simple): the same save sent again, after its answer was
-- lost, gets this product back instead of making a second one (#232).
-- Goes with its product.
CREATE TABLE pms_product_create_keys (
    tenant_id       UUID        NOT NULL,
    idempotency_key TEXT        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 100),
    product_id      UUID        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, idempotency_key)
);
CREATE INDEX pms_product_create_keys_product_idx ON pms_product_create_keys (product_id);
ALTER TABLE pms_product_create_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE pms_product_create_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pms_product_create_keys
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE pms_product_create_keys;
