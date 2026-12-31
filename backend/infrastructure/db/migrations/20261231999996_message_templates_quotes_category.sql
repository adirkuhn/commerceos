-- +goose Up
-- #409 phase 2: the emails sent with a quote (to read, to answer online,
-- signed) are Message Center templates of their own category.
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom', 'invoices', 'quotes'));

-- +goose Down
DELETE FROM message_templates WHERE category = 'quotes';
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom', 'invoices'));
