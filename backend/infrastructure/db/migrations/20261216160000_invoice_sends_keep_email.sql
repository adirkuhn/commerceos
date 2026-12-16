-- +goose Up

-- An invoice email keeps whom it went to and its text (filled in) once
-- it went or failed: invoice_sends is the one record of that email, read
-- by the Message Center's Sent list. Only a cancelled email (it never
-- went) and a send marked by hand keep none. Emails sent before this
-- change kept nothing; they stay as they are.
ALTER TABLE invoice_sends DROP CONSTRAINT invoice_sends_email_kept;
ALTER TABLE invoice_sends ADD CONSTRAINT invoice_sends_email_kept CHECK (
    ((recipients IS NULL AND subject IS NULL AND body IS NULL)
        OR (method = 'email' AND cancelled_at IS NULL))
    AND (NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL)
        OR (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)));

-- The Sent list: a shop's invoice emails, newest first by when they
-- went, failed, started or are planned for.
CREATE INDEX invoice_sends_sent_list_idx
    ON invoice_sends (tenant_id, (COALESCE(sent_at, failed_at, claimed_at, scheduled_for)) DESC, id DESC)
    WHERE method = 'email' AND cancelled_at IS NULL;

-- +goose Down
DROP INDEX invoice_sends_sent_list_idx;
UPDATE invoice_sends SET recipients = NULL, subject = NULL, body = NULL
    WHERE NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL);
ALTER TABLE invoice_sends DROP CONSTRAINT invoice_sends_email_kept;
ALTER TABLE invoice_sends ADD CONSTRAINT invoice_sends_email_kept CHECK (
    (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
    = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL));
