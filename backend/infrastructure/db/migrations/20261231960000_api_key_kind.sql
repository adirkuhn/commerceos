-- +goose Up
-- #344: a key is a storefront key (may sit in a shopper's browser; every
-- existing key) or a server key (a secret for a shop's own server, the only
-- kind that may read or change a customer's contact details).
ALTER TABLE storefront_api_keys ADD COLUMN kind TEXT NOT NULL DEFAULT 'storefront'
    CHECK (kind IN ('storefront', 'server'));

-- +goose Down
ALTER TABLE storefront_api_keys DROP COLUMN kind;
