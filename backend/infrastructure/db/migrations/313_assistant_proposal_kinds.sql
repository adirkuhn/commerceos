-- +goose Up
-- The assistant can also propose a new customer, a draft invoice, and a
-- change to a draft quote or invoice.
ALTER TABLE assistant_proposals DROP CONSTRAINT assistant_proposals_kind_check;
ALTER TABLE assistant_proposals ADD CONSTRAINT assistant_proposals_kind_check
    CHECK (kind IN ('create_quote', 'convert_quote', 'create_customer', 'create_invoice', 'update_draft'));

-- +goose Down
DELETE FROM assistant_proposals WHERE kind IN ('create_customer', 'create_invoice', 'update_draft');
ALTER TABLE assistant_proposals DROP CONSTRAINT assistant_proposals_kind_check;
ALTER TABLE assistant_proposals ADD CONSTRAINT assistant_proposals_kind_check
    CHECK (kind IN ('create_quote', 'convert_quote'));
