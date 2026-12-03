-- +goose Up

-- A shop's mailbox for incoming documents (domain/emailin): read over
-- IMAP every few minutes while enabled. The password is encrypted with
-- the integrations secret, as AI and channel credentials are. failures and
-- next_attempt_at put the next check off after errors.
CREATE TABLE incoming_mailboxes (
    tenant_id          UUID        PRIMARY KEY,
    enabled            BOOLEAN     NOT NULL DEFAULT FALSE,
    host               TEXT        NOT NULL CHECK (char_length(host) BETWEEN 1 AND 253),
    port               INT         NOT NULL CHECK (port BETWEEN 1 AND 65535),
    security           TEXT        NOT NULL CHECK (security IN ('tls', 'starttls', 'none')),
    username           TEXT        NOT NULL CHECK (char_length(username) BETWEEN 1 AND 320),
    password_encrypted TEXT        NOT NULL,
    folder             TEXT        NOT NULL DEFAULT 'INBOX' CHECK (char_length(folder) BETWEEN 1 AND 200),
    processed_folder   TEXT        NOT NULL DEFAULT '' CHECK (char_length(processed_folder) <= 200),
    failures           INT         NOT NULL DEFAULT 0 CHECK (failures >= 0),
    next_attempt_at    TIMESTAMPTZ,
    last_checked_at    TIMESTAMPTZ,
    last_error_code    TEXT        NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- A mail whose files became incoming documents. message_key is a hash of
-- its Message-ID (or of the whole mail) so no mail is added twice; the
-- sender and subject are shown on its documents.
CREATE TABLE incoming_emails (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    message_key TEXT        NOT NULL CHECK (char_length(message_key) = 64),
    sender      TEXT        NOT NULL DEFAULT '' CHECK (char_length(sender) <= 320),
    subject     TEXT        NOT NULL DEFAULT '' CHECK (char_length(subject) <= 500),
    received_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, message_key),
    UNIQUE (tenant_id, id)
);

ALTER TABLE incoming_documents
    ADD COLUMN email_id UUID,
    ADD FOREIGN KEY (tenant_id, email_id) REFERENCES incoming_emails (tenant_id, id) ON DELETE SET NULL (email_id);
CREATE INDEX incoming_documents_email ON incoming_documents (email_id) WHERE email_id IS NOT NULL;

ALTER TABLE incoming_mailboxes ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_mailboxes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_mailboxes
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE incoming_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_emails FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_emails
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('incoming_email', TRUE, 5)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'incoming_email';
DROP INDEX incoming_documents_email;
ALTER TABLE incoming_documents DROP COLUMN email_id;
DROP TABLE incoming_emails;
DROP TABLE incoming_mailboxes;
