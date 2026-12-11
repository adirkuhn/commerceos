-- +goose Up

-- A storefront's shipping price as shoppers see it: VAT included (taken
-- out of it, the shipping following the VAT of the goods) or on top.
-- Included, as shoppers are shown consumer prices.
ALTER TABLE sales_channels ADD COLUMN shipping_includes_vat BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE sales_channels DROP COLUMN shipping_includes_vat;
