-- +goose Up
-- A Bol offer belongs to one EAN: Bol never changes an offer's EAN, a
-- different EAN needs a different offer. The listing keeps the EAN its
-- offer was made for (Bol's state, not derivable from the product: the
-- product's barcode can change after the offer exists), so a push can see
-- that the product's EAN no longer matches its offer and stop instead of
-- sending one article's stock to another article's offer. '' means not
-- known yet: filled when an offer is created or linked, and for listings
-- made before this column on their next push (read from Bol).
--
-- The index serves "which listing holds the offer for this EAN" (a
-- product whose EAN's offer is linked to another product), per connection.
ALTER TABLE product_channel_listings ADD COLUMN external_ean TEXT NOT NULL DEFAULT '';
CREATE INDEX product_channel_listings_connection_external_ean_idx
    ON product_channel_listings (connection_id, external_ean) WHERE external_ean <> '';

-- +goose Down
DROP INDEX IF EXISTS product_channel_listings_connection_external_ean_idx;
ALTER TABLE product_channel_listings DROP COLUMN external_ean;
