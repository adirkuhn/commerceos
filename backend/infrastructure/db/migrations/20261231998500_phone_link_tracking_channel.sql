-- +goose Up
-- #374: a WhatsApp confirmation link may carry the tracking channel the
-- customer chose on the shop's site; it is set once the number is
-- confirmed, never before. Empty: the choice is left as it is.
ALTER TABLE customer_phone_verifications
    ADD COLUMN tracking_channel TEXT NOT NULL DEFAULT ''
        CHECK (tracking_channel IN ('', 'whatsapp', 'both'));

-- +goose Down
ALTER TABLE customer_phone_verifications DROP COLUMN tracking_channel;
