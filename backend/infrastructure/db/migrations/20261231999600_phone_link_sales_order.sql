-- +goose Up
-- #386: a WhatsApp confirmation link remembers the order it was asked for
-- with (order_number), so the replies about the number go in that order's
-- language. No foreign key: a deleted order only leaves the reply to the
-- customer's other languages. NULL: asked for without an order.
ALTER TABLE customer_phone_verifications ADD COLUMN sales_order_id UUID NULL;

-- +goose Down
ALTER TABLE customer_phone_verifications DROP COLUMN sales_order_id;
