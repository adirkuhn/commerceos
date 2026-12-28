-- +goose Up

-- Validates the checks 20261231400000 added NOT VALID; this takes only a
-- lock that lets writes go on while the table is scanned.
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_goods_check;
ALTER TABLE sales_order_refunds VALIDATE CONSTRAINT sales_order_refunds_dispatch_state_check;

-- +goose Down
SELECT 1;
