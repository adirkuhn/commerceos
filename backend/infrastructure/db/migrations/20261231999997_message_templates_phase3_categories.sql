-- +goose Up
-- #409 phase 3: the account emails (sign-in link, newsletter confirmation,
-- email change, WhatsApp link), the supplier issues email and the staff
-- notifications are Message Center templates of their own categories.
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom', 'invoices', 'quotes',
                        'account', 'suppliers', 'staff'));

-- +goose Down
DELETE FROM message_templates WHERE category IN ('account', 'suppliers', 'staff');
ALTER TABLE message_templates DROP CONSTRAINT message_templates_category_check;
ALTER TABLE message_templates ADD CONSTRAINT message_templates_category_check
    CHECK (category IN ('purchase', 'order_status', 'stock_info', 'tracking', 'custom', 'invoices', 'quotes'));
