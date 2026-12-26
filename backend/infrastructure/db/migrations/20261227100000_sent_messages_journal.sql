-- +goose Up

-- Every message is saved before it is sent (#297 part 3): sent_emails
-- becomes the journal of every email and WhatsApp message CommerceOS
-- sends that is not a document's own (invoice, quote and order emails
-- stay in their sends, read by the Sent list from there).
--
-- A message is saved as 'sending' before it goes and ends 'sent' or
-- 'failed'; one still 'sending' after a while is shown as unknown (read,
-- not stored -- see domain/sendstate.StuckAfter) and never sent again by
-- itself. dedupe_key makes a redelivered event find the message it
-- already saved instead of sending a second one. channel, the links to
-- the order and customer, who sent it (sent_by, a user id) and its
-- Message-ID (for read receipts, filled by a later change) are new.
--
-- Constant defaults and nullable columns add without rewriting the
-- table; the changed checks are added NOT VALID so they do not scan it
-- under this lock (the next migration validates them). The previous
-- release writes only email, old sources and old states, which the new
-- checks allow.
ALTER TABLE sent_emails
    ADD COLUMN channel        TEXT NOT NULL DEFAULT 'email',
    ADD COLUMN sales_order_id UUID,
    ADD COLUMN customer_id    UUID,
    ADD COLUMN sent_by        TEXT NOT NULL DEFAULT '',
    ADD COLUMN message_id     TEXT,
    ADD COLUMN dedupe_key     TEXT,
    ADD COLUMN finished_at    TIMESTAMPTZ;
ALTER TABLE sent_emails
    ADD CONSTRAINT sent_emails_channel_check CHECK (channel IN ('email', 'whatsapp')) NOT VALID,
    ADD CONSTRAINT sent_emails_dedupe_key_check CHECK (char_length(dedupe_key) BETWEEN 1 AND 200) NOT VALID;
ALTER TABLE sent_emails DROP CONSTRAINT sent_emails_source_check;
ALTER TABLE sent_emails ADD CONSTRAINT sent_emails_source_check
    CHECK (source IN ('automation', 'notification', 'sign_in_link', 'newsletter', 'supplier_issues',
                      'payment_reminder', 'signed_quote', 'order_update', 'whatsapp_bot')) NOT VALID;
ALTER TABLE sent_emails DROP CONSTRAINT sent_emails_status_check;
ALTER TABLE sent_emails ADD CONSTRAINT sent_emails_status_check
    CHECK (status IN ('sending', 'sent', 'failed', 'skipped')) NOT VALID;

-- A quote's or an order confirmation's email keeps whom it went to and
-- its text once it went or failed, as invoice_sends does since
-- 20261216160000: the send is the one record of that email, read by the
-- Sent list. A cancelled email and a send marked by hand keep none; the
-- previous release, which forgets the email once it ends, still fits.
-- error is why a failed one failed.
ALTER TABLE quote_sends ADD COLUMN error TEXT NOT NULL DEFAULT '';
ALTER TABLE sales_order_sends ADD COLUMN error TEXT NOT NULL DEFAULT '';
ALTER TABLE quote_sends DROP CONSTRAINT quote_sends_email_kept;
ALTER TABLE quote_sends ADD CONSTRAINT quote_sends_email_kept CHECK (
    ((recipients IS NULL AND subject IS NULL AND body IS NULL)
        OR (method = 'email' AND cancelled_at IS NULL))
    AND (NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL)
        OR (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL))) NOT VALID;
ALTER TABLE sales_order_sends DROP CONSTRAINT sales_order_sends_email_kept;
ALTER TABLE sales_order_sends ADD CONSTRAINT sales_order_sends_email_kept CHECK (
    ((recipients IS NULL AND subject IS NULL AND body IS NULL)
        OR (method = 'email' AND cancelled_at IS NULL))
    AND (NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL)
        OR (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL))) NOT VALID;

-- How long a shop keeps its saved messages: keep_days NULL (the default,
-- also for a shop without a row) keeps them forever. The
-- purge_sent_messages job deletes older ones once a day.
CREATE TABLE sent_email_settings (
    tenant_id  UUID        PRIMARY KEY,
    keep_days  INTEGER     CHECK (keep_days BETWEEN 1 AND 36500),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE sent_email_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE sent_email_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sent_email_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('purge_sent_messages', TRUE, 1440)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'purge_sent_messages';
DROP TABLE sent_email_settings;

UPDATE quote_sends SET recipients = NULL, subject = NULL, body = NULL
    WHERE NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL);
UPDATE sales_order_sends SET recipients = NULL, subject = NULL, body = NULL
    WHERE NOT (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL);
ALTER TABLE quote_sends DROP CONSTRAINT quote_sends_email_kept;
ALTER TABLE quote_sends ADD CONSTRAINT quote_sends_email_kept CHECK (
    (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
    = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL));
ALTER TABLE sales_order_sends DROP CONSTRAINT sales_order_sends_email_kept;
ALTER TABLE sales_order_sends ADD CONSTRAINT sales_order_sends_email_kept CHECK (
    (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
    = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL));
ALTER TABLE quote_sends DROP COLUMN error;
ALTER TABLE sales_order_sends DROP COLUMN error;

-- Messages the older code has no word for go: WhatsApp messages and the
-- new sources; one still sending is kept as failed.
DELETE FROM sent_emails WHERE channel <> 'email'
    OR source IN ('payment_reminder', 'signed_quote', 'order_update', 'whatsapp_bot');
UPDATE sent_emails SET status = 'failed', reason = 'unknown: saved as sending, never ended' WHERE status = 'sending';
ALTER TABLE sent_emails DROP CONSTRAINT sent_emails_status_check;
ALTER TABLE sent_emails ADD CONSTRAINT sent_emails_status_check CHECK (status IN ('sent', 'failed', 'skipped'));
ALTER TABLE sent_emails DROP CONSTRAINT sent_emails_source_check;
ALTER TABLE sent_emails ADD CONSTRAINT sent_emails_source_check
    CHECK (source IN ('automation', 'notification', 'sign_in_link', 'newsletter', 'supplier_issues'));
ALTER TABLE sent_emails
    DROP COLUMN channel, DROP COLUMN sales_order_id, DROP COLUMN customer_id, DROP COLUMN sent_by,
    DROP COLUMN message_id, DROP COLUMN dedupe_key, DROP COLUMN finished_at;
