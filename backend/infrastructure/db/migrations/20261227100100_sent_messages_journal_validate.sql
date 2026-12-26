-- +goose Up

-- Validates the checks the previous migration added NOT VALID: VALIDATE
-- CONSTRAINT scans each table under a lock that lets writes go on.
ALTER TABLE sent_emails VALIDATE CONSTRAINT sent_emails_channel_check;
ALTER TABLE sent_emails VALIDATE CONSTRAINT sent_emails_dedupe_key_check;
ALTER TABLE sent_emails VALIDATE CONSTRAINT sent_emails_source_check;
ALTER TABLE sent_emails VALIDATE CONSTRAINT sent_emails_status_check;
ALTER TABLE quote_sends VALIDATE CONSTRAINT quote_sends_email_kept;
ALTER TABLE sales_order_sends VALIDATE CONSTRAINT sales_order_sends_email_kept;

-- +goose Down
-- Nothing to undo: the previous migration's Down puts the checks back.
SELECT 1;
