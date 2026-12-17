-- +goose Up
-- The buyer's VAT number as given for an order (a WooCommerce VAT plugin's
-- checkout field, read from the order's meta). Part of the order's billing
-- details; an invoice made from the order takes it before the customer's.
-- '' when the order has none, like the other billing fields.
ALTER TABLE sales_orders ADD COLUMN billing_vat_number TEXT NOT NULL DEFAULT '';

-- The order meta keys a WooCommerce connection reads that VAT number from,
-- in order. NULL: the built-in list of the common VAT plugins' keys
-- (domain/integrations.DefaultWooVATNumberMetaKeys), so a connection that
-- never set its own follows that list as it improves.
ALTER TABLE integration_connections ADD COLUMN woo_vat_number_meta_keys TEXT[];

-- +goose Down
ALTER TABLE integration_connections DROP COLUMN woo_vat_number_meta_keys;
ALTER TABLE sales_orders DROP COLUMN billing_vat_number;
