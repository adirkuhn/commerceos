-- +goose Up
-- The key is unique per tenant and user now
-- (pms_product_create_keys_scope_idx), not per tenant (#239).
ALTER TABLE pms_product_create_keys DROP CONSTRAINT pms_product_create_keys_pkey;

-- +goose Down
-- One user's key may be another's too: keep the oldest of each.
DELETE FROM pms_product_create_keys k
 USING pms_product_create_keys o
 WHERE o.tenant_id = k.tenant_id AND o.idempotency_key = k.idempotency_key
   AND (o.created_at, o.product_id) < (k.created_at, k.product_id);
ALTER TABLE pms_product_create_keys ADD PRIMARY KEY (tenant_id, idempotency_key);
