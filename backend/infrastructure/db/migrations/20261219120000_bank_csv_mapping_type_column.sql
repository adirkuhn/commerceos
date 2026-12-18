-- +goose Up

-- A payment provider's payout CSV can name what each row is (a payment,
-- a refund, a chargeback, a fee) in a column of its own: without it a
-- chargeback reads as a refund. Optional, like the fee column.
ALTER TABLE bank_csv_mappings ADD COLUMN type_column INT CHECK (type_column >= 0);

-- +goose Down
ALTER TABLE bank_csv_mappings DROP COLUMN type_column;
