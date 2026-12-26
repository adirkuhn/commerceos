-- +goose Up

-- The sales channel's own id of the order line (WooCommerce: the order
-- item id), as the channel sent it with the order (#295). A refund through
-- the channel names the line it comes off, so the shop's own tax reports
-- stay right. NULL for a line from a channel that sends none, and for
-- lines imported before this column: those are refunded by amount only.
-- A plain nullable column: no rewrite, no scan, nothing to backfill.
ALTER TABLE sales_order_line_items ADD COLUMN IF NOT EXISTS channel_line_id TEXT;

-- +goose Down
ALTER TABLE sales_order_line_items DROP COLUMN IF EXISTS channel_line_id;
