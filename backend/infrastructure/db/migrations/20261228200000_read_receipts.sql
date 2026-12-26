-- +goose Up

-- Read receipts (#297 part 3). Every email goes out with its own
-- Message-ID, kept with the sent message so a receipt (RFC 8098) that
-- comes back to the mailbox email-in reads can be matched to it: a saved
-- message keeps it in sent_emails.message_id (since 20261227100000); a
-- document's send emails each address on its own, and message_ids keeps
-- their Message-IDs in the order of recipients. NULL for sends from
-- before (and from the previous release, which does not write it).
ALTER TABLE invoice_sends ADD COLUMN message_ids TEXT[];
ALTER TABLE quote_sends ADD COLUMN message_ids TEXT[];
ALTER TABLE sales_order_sends ADD COLUMN message_ids TEXT[];

-- Whether a shop asks its customers' mail apps for read receipts (it does
-- unless it switched them off; also for a shop without a row) and the
-- address they go to (NULL: the address each email goes out from).
CREATE TABLE read_receipt_settings (
    tenant_id  UUID        PRIMARY KEY,
    ask        BOOLEAN     NOT NULL DEFAULT TRUE,
    address    TEXT        CHECK (char_length(address) BETWEEN 3 AND 254),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE read_receipt_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE read_receipt_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON read_receipt_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- One row per email a receipt said was displayed: the first read stands,
-- a second receipt changes nothing. sent_id is the saved message
-- (sent_emails) or the document's send (invoice_sends, quote_sends,
-- sales_order_sends; source says which) and goes with it when a saved
-- message is deleted; recipient is the address the email went to.
CREATE TABLE sent_message_reads (
    tenant_id  UUID        NOT NULL,
    message_id TEXT        NOT NULL CHECK (char_length(message_id) BETWEEN 3 AND 998),
    sent_id    UUID        NOT NULL,
    source     TEXT        NOT NULL,
    recipient  TEXT        NOT NULL,
    read_at    TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, message_id)
);
CREATE INDEX sent_message_reads_sent_idx ON sent_message_reads (tenant_id, sent_id);
ALTER TABLE sent_message_reads ENABLE ROW LEVEL SECURITY;
ALTER TABLE sent_message_reads FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sent_message_reads
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE sent_message_reads;
DROP TABLE read_receipt_settings;
ALTER TABLE sales_order_sends DROP COLUMN message_ids;
ALTER TABLE quote_sends DROP COLUMN message_ids;
ALTER TABLE invoice_sends DROP COLUMN message_ids;
