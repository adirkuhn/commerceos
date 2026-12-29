-- +goose Up
-- The gateway's global key, encrypted like the instance key: optional, read
-- only server-side to ask Evolution GO which number is linked (#368).
ALTER TABLE integration_connections ADD COLUMN whatsapp_gateway_admin_key_encrypted TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE integration_connections DROP COLUMN whatsapp_gateway_admin_key_encrypted;
