-- +goose Up

-- Validates the check 20261230100000 added NOT VALID; this takes only a
-- lock that lets writes go on while the table is scanned.
ALTER TABLE sales_orders VALIDATE CONSTRAINT sales_orders_language_check;

-- +goose Down
SELECT 1;
