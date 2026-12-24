-- +goose Up

-- A draft invoice made from a sales order follows the order's refunds
-- (#295): a refund recorded while it is a draft takes the refunded units
-- off its lines. lines_edited says the shop changed the draft's lines by
-- hand, so they are no longer made again from the order; refund_review
-- says a refund came in that its lines do not have, for the shop to check.
ALTER TABLE invoices
    ADD COLUMN lines_edited BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN refund_review BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE invoices
    DROP COLUMN refund_review,
    DROP COLUMN lines_edited;
