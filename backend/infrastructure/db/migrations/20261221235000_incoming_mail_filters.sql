-- +goose Up

-- Not every mail to the shop's mailbox for incoming documents is a bill
-- (domain/emailin, filter.go). A mail with only text becomes a document
-- when it reads like a bill or its sender's domain is a known supplier's:
-- the domain of a supplier's email address, or of a mail that brought a
-- document a supplier was set on. mail_domain() reads the domain of an
-- address, bare or as "Name <a@b.com>", lower-cased; the indexes on it
-- keep that lookup an index scan.
-- +goose StatementBegin
CREATE FUNCTION mail_domain(v TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN NULLIF(lower(substring(coalesce(v, '') from '@([^@<>[:space:]]+)>?[[:space:]]*$')), '');
-- +goose StatementEnd

CREATE INDEX suppliers_mail_domain_idx ON suppliers (tenant_id, mail_domain(email)) WHERE email <> '';
CREATE INDEX incoming_emails_mail_domain_idx ON incoming_emails (tenant_id, mail_domain(sender));

-- Addresses (name@example.com) and whole domains (example.com, with its
-- subdomains) whose mails become no documents, with or without files.
CREATE TABLE incoming_ignored_senders (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    sender     TEXT        NOT NULL CHECK (char_length(sender) BETWEEN 1 AND 320 AND sender = lower(sender)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, sender)
);

-- Mails that became no document: from an ignored sender, or with only
-- text that was no bill. They were marked read and moved like the others;
-- kept 90 days so the shop sees what was left out. message_key is the
-- mail's hash, as on incoming_emails.
CREATE TABLE incoming_skipped_emails (
    tenant_id   UUID        NOT NULL,
    message_key TEXT        NOT NULL CHECK (char_length(message_key) = 64),
    sender      TEXT        NOT NULL DEFAULT '' CHECK (char_length(sender) <= 320),
    subject     TEXT        NOT NULL DEFAULT '' CHECK (char_length(subject) <= 500),
    received_at TIMESTAMPTZ,
    reason      TEXT        NOT NULL CHECK (reason IN ('ignored_sender', 'not_a_bill')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, message_key)
);
CREATE INDEX incoming_skipped_emails_created_idx ON incoming_skipped_emails (tenant_id, created_at DESC);

ALTER TABLE incoming_ignored_senders ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_ignored_senders FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_ignored_senders
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE incoming_skipped_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_skipped_emails FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_skipped_emails
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE incoming_skipped_emails;
DROP TABLE incoming_ignored_senders;
DROP INDEX incoming_emails_mail_domain_idx;
DROP INDEX suppliers_mail_domain_idx;
DROP FUNCTION mail_domain(TEXT);
