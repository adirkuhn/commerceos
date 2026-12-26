-- +goose Up

-- Validates the check 20261231300000 added NOT VALID; this takes only a
-- lock that lets writes go on while the table is scanned.
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_check_outcome_check;

-- +goose Down
SELECT 1;
