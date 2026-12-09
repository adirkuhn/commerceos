-- +goose Up
-- An invoice recorded from elsewhere (a till's sale booked in Moneybird, a
-- webshop's invoice) may invoice an order that is in the shop too: it is
-- then that order's invoice, so the order is not invoiced again. A credit
-- note or a recurring invoice is still never recorded from elsewhere.
ALTER TABLE invoices DROP CONSTRAINT invoices_external_alone;
ALTER TABLE invoices ADD CONSTRAINT invoices_external_alone
    CHECK (NOT external OR (credits_invoice_id IS NULL AND recurring_invoice_id IS NULL));

-- Finding the order an imported invoice names (by number or by its id where
-- it came from), a batch of references at a time. The looked-up column
-- leads: the tenant policy is no index condition.
CREATE INDEX sales_orders_number_idx ON sales_orders (number, tenant_id);
CREATE INDEX sales_orders_external_order_idx ON sales_orders (external_order_id, tenant_id);
-- Finding the recorded invoice an order that came in later is invoiced by.
CREATE INDEX invoices_unlinked_reference_idx ON invoices (reference, tenant_id)
    WHERE external AND sales_order_id IS NULL;

-- +goose Down
DROP INDEX invoices_unlinked_reference_idx;
DROP INDEX sales_orders_external_order_idx;
DROP INDEX sales_orders_number_idx;
UPDATE invoices SET sales_order_id = NULL WHERE external;
ALTER TABLE invoices DROP CONSTRAINT invoices_external_alone;
ALTER TABLE invoices ADD CONSTRAINT invoices_external_alone
    CHECK (NOT external OR (credits_invoice_id IS NULL AND sales_order_id IS NULL AND recurring_invoice_id IS NULL));
