-- +goose Up
-- Staff's choice, as packing finishes, to tell the customer what packing
-- refunded or replaced (#297), and their personal note in that message.
-- NULL: no finish tried yet (or finished by the previous release). The
-- Message Center reads notify_customer to keep "Refund under review" from
-- a customer who was told about the same refund already. A nullable
-- column and a constant default add without rewriting the table; the
-- previous release neither reads nor writes them.
ALTER TABLE packing_sessions
    ADD COLUMN notify_customer BOOLEAN,
    ADD COLUMN customer_note   TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE packing_sessions
    DROP COLUMN IF EXISTS notify_customer,
    DROP COLUMN IF EXISTS customer_note;
