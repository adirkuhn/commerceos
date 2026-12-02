-- +goose Up

-- Numbered 901: fixes on master while feat/booking is open take
-- 900 and up (see 900_bol_variant_overrides.sql).

-- The sales channel's own reference for the item sold, as the channel sent
-- it with the order (Bol: the offer's reference, the seller's internal
-- reference). Kept on the line as at sale time, like name and barcode: the
-- offer's reference can change afterwards. NULL when the channel sent none.
ALTER TABLE sales_order_line_items
    ADD COLUMN channel_reference TEXT
        CONSTRAINT sales_order_line_items_channel_reference_length
        CHECK (channel_reference IS NULL OR (channel_reference <> '' AND char_length(channel_reference) <= 100));

-- +goose Down
ALTER TABLE sales_order_line_items DROP COLUMN channel_reference;
