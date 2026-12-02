-- +goose Up

-- The email an invoice is sent with (subject and message) is a workflow
-- text of its own kind, per language; a language without one sends the
-- standard email.
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body', 'email_subject', 'email_body'));

-- How each invoice went (or goes) to its customer: emailed, or marked as
-- sent by the shop itself. An email planned for later keeps whom it goes
-- to and its text until it is sent or cancelled, then forgets them; what
-- was sent is the invoice's own, so nothing else is copied. Whether an
-- invoice was sent is read from here (its latest sent_at).
CREATE TABLE invoice_sends (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID        NOT NULL,
    invoice_id    UUID        NOT NULL,
    method        TEXT        NOT NULL CHECK (method IN ('email', 'manual')),
    attach_ubl    BOOLEAN     NOT NULL DEFAULT FALSE,
    recipients    TEXT[],
    subject       TEXT,
    body          TEXT,
    scheduled_for TIMESTAMPTZ,
    sent_at       TIMESTAMPTZ,
    cancelled_at  TIMESTAMPTZ,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE,
    -- Either sent, cancelled or still planned; only a planned email keeps
    -- its email, and only an email is planned or carries a UBL file.
    CONSTRAINT invoice_sends_state CHECK (num_nonnulls(sent_at, cancelled_at) <= 1
        AND (sent_at IS NOT NULL OR scheduled_for IS NOT NULL)),
    CONSTRAINT invoice_sends_email_kept CHECK ((recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
        = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL)),
    CONSTRAINT invoice_sends_manual CHECK (method = 'email' OR (scheduled_for IS NULL AND NOT attach_ubl))
);
CREATE INDEX invoice_sends_invoice_idx ON invoice_sends (invoice_id, created_at);
CREATE INDEX invoice_sends_waiting_idx ON invoice_sends (scheduled_for)
    WHERE sent_at IS NULL AND cancelled_at IS NULL;
ALTER TABLE invoice_sends ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_sends FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_sends
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Every five minutes: send the emails whose planned time has come.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('invoice_scheduled_sends', TRUE, 5)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'invoice_scheduled_sends';
DROP TABLE invoice_sends;
DELETE FROM invoice_workflow_texts WHERE kind IN ('email_subject', 'email_body');
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body'));
