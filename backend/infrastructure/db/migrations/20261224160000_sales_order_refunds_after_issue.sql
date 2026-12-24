-- +goose Up

-- A refund recorded after its order's invoice was issued is not in that
-- invoice's lines (#295): a credit note credits it. after_invoice_issued
-- says so. It is set together with invoice_id (the issued invoice its
-- negative payment goes on) and credit_note_id (the draft or issued
-- credit note made for it). When that credit note is deleted the refund
-- keeps after_invoice_issued and loses credit_note_id: it is to be
-- credited again, by hand ("Make credit note"), never by itself.
--
-- A refund linked to an invoice without it (made net of it, PR 2) keeps
-- false. A credit note link implies after_invoice_issued; the check holds
-- it. A constant default adds the column without rewriting the table;
-- the check is added NOT VALID, so it does not scan the table under this
-- lock, and the next migration validates it. The previous release never
-- writes credit_note_id, so it keeps the check.
ALTER TABLE sales_order_refunds
    ADD COLUMN after_invoice_issued BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_credit_note_after_issue_check
    CHECK (credit_note_id IS NULL OR after_invoice_issued) NOT VALID;

-- +goose Down
ALTER TABLE sales_order_refunds DROP COLUMN after_invoice_issued;
