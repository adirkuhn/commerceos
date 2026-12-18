-- +goose Up

-- Why an invoice email failed, as the mail server (or the app) said it:
-- shown in the Message Center's Sent list. Kept on one line, at most 500
-- characters, never a password (invoices.FailReason). Only a failed
-- send has one; sends that failed before this change have none.
ALTER TABLE invoice_sends ADD COLUMN error text;
ALTER TABLE invoice_sends ADD CONSTRAINT invoice_sends_error_when_failed
    CHECK (error IS NULL OR (failed_at IS NOT NULL AND char_length(error) <= 500));

-- +goose Down
ALTER TABLE invoice_sends DROP CONSTRAINT invoice_sends_error_when_failed;
ALTER TABLE invoice_sends DROP COLUMN error;
