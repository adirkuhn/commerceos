-- +goose Up

-- Validates the check the previous migration added NOT VALID: VALIDATE
-- CONSTRAINT scans the refunds under a lock that lets writes go on.
ALTER TABLE sales_order_refunds
    VALIDATE CONSTRAINT sales_order_refunds_credit_note_after_issue_check;

-- +goose Down
-- Nothing to undo: the previous migration's Down drops the column and
-- its check.
SELECT 1;
