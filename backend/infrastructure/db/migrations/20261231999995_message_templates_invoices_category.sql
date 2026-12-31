-- +goose Up
-- #409: the emails sent with an invoice, a credit note or a reminder are
-- Message Center templates of their own category.
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom', 'invoices'));

-- +goose Down
DELETE FROM message_templates WHERE category = 'invoices';
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom'));
