-- +goose Up

-- Validates the checks 20261226100000 added NOT VALID; this takes only a
-- lock that lets writes go on while the table is scanned.
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_state_check;
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_dispatch_state_check;
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_check_outcome_check;
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_dispatch_lengths_check;

-- +goose Down
SELECT 1;
