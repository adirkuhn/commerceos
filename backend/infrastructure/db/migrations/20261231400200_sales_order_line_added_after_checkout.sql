-- +goose Up

-- #335: a line added while picking or packing is not in what the customer
-- paid at checkout (it is paid with the refund it came off, or still
-- owed), so the invoice's order payment leaves it out. false for every
-- line there is: adding a column with a constant default rewrites
-- nothing, and the previous release neither reads nor writes it.
ALTER TABLE sales_order_line_items ADD COLUMN added_after_checkout BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sales_order_line_items DROP COLUMN IF EXISTS added_after_checkout;
