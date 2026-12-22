-- +goose Up

-- A shop can let KVK searches use the public search of the KVK website
-- while its official KVK API is not set up (domain/lookups KVKSource).
-- Experimental and unofficial, so off until an owner or admin switches it
-- on. lookup_settings already has row-level security per tenant.
ALTER TABLE lookup_settings ADD COLUMN kvk_website_enabled BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE lookup_settings DROP COLUMN kvk_website_enabled;
