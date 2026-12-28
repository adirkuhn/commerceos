-- +goose Up

-- #335: a refund made while packing keeps the value of the items it gives
-- back (goods_minor_units, what an invoice or credit note credits) apart
-- from the money paid back (amount_minor_units, what its route sends),
-- since items added with a price come off the money. NULL: the two are
-- the same, as for every refund recorded before -- nothing is rewritten,
-- and the previous release neither reads nor writes it.
--
-- dispatch_state gains 'settled': the added items cost as much as the
-- refund or more, so nothing is paid back or sent. The checks are added
-- NOT VALID (validated by the next migration) so they do not scan the
-- table under this lock.
ALTER TABLE sales_order_refunds ADD COLUMN goods_minor_units BIGINT;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_goods_check CHECK (goods_minor_units IS NULL OR goods_minor_units >= amount_minor_units) NOT VALID;
ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_dispatch_state_check;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_dispatch_state_check CHECK (dispatch_state IN
        ('pending', 'paid_automatically', 'by_hand', 'failed', 'check_by_hand', 'paid_by_hand', 'not_needed', 'settled')) NOT VALID;

-- +goose Down
UPDATE sales_order_refunds SET dispatch_state = 'paid_by_hand' WHERE dispatch_state = 'settled';
ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_dispatch_state_check;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_dispatch_state_check CHECK (dispatch_state IN
        ('pending', 'paid_automatically', 'by_hand', 'failed', 'check_by_hand', 'paid_by_hand', 'not_needed')) NOT VALID;
ALTER TABLE sales_order_refunds DROP CONSTRAINT IF EXISTS sales_order_refunds_goods_check;
ALTER TABLE sales_order_refunds DROP COLUMN IF EXISTS goods_minor_units;
