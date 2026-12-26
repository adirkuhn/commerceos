-- +goose Up

-- Reading a refund paid automatically again, some time later (#295,
-- part 3): a payment provider may refuse a refund after the channel said
-- it was paid (the Revolut plugin for WooCommerce then deletes the
-- WooCommerce refund). recheck_due_at is when the refund_dispatch job
-- reads its route again -- set when it is recorded paid, from the payment
-- method's "check again after" at that moment; NULL when it is not read
-- again. rechecked_at is when that was done. A refund gone from its
-- route is open again, check_by_hand, with the new check_outcome
-- 'disappeared'.
--
-- Nullable, without defaults: adding them rewrites nothing, and the
-- previous release neither reads nor writes them (it reads
-- 'disappeared' as an unknown check outcome, never sent by itself). The
-- check is swapped NOT VALID (validated by the next migration) so it does
-- not scan the table under this lock.
ALTER TABLE sales_order_refunds
    ADD COLUMN recheck_due_at TIMESTAMPTZ,
    ADD COLUMN rechecked_at   TIMESTAMPTZ;

ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_check_outcome_check;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_check_outcome_check CHECK (check_outcome IN
        ('', 'unclear', 'unreachable', 'candidate', 'too_soon', 'amount_differs', 'not_paid', 'none_found', 'never_sent', 'disappeared')) NOT VALID;

-- +goose Down
UPDATE sales_order_refunds SET check_outcome = 'none_found' WHERE check_outcome = 'disappeared';
ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_check_outcome_check;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_check_outcome_check CHECK (check_outcome IN
        ('', 'unclear', 'unreachable', 'candidate', 'too_soon', 'amount_differs', 'not_paid', 'none_found', 'never_sent'));
ALTER TABLE sales_order_refunds
    DROP COLUMN IF EXISTS rechecked_at,
    DROP COLUMN IF EXISTS recheck_due_at;
