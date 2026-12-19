-- +goose Up

-- An idempotency key is each user's own, and kept with the fingerprint of
-- the request it was used for: sent again with another request it is
-- refused (IDEMPOTENCY_KEY_REUSED) instead of returning the first product
-- (#239). Keys older than a day are forgotten when the tenant next
-- remembers one. Rows from before have no user and no fingerprint: no
-- request finds them, and they are forgotten a day on like any other.
-- The next migrations index the new scope and drop the per-tenant key.
ALTER TABLE pms_product_create_keys ADD COLUMN user_id UUID;
ALTER TABLE pms_product_create_keys ADD COLUMN request_fingerprint TEXT;

-- +goose Down
ALTER TABLE pms_product_create_keys DROP COLUMN request_fingerprint;
ALTER TABLE pms_product_create_keys DROP COLUMN user_id;
