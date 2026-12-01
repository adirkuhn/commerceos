-- +goose Up

-- Payment reminders (domain/workflows Reminders): a workflow may remind its
-- late invoices by itself, first reminder_first_days after the due date,
-- then every reminder_repeat_days, reminder_max in all. Off by default;
-- reminders can be sent by hand either way.
ALTER TABLE invoice_workflows
    ADD COLUMN reminders_on         BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN reminder_first_days  INTEGER NOT NULL DEFAULT 7 CHECK (reminder_first_days BETWEEN 1 AND 365),
    ADD COLUMN reminder_repeat_days INTEGER NOT NULL DEFAULT 14 CHECK (reminder_repeat_days BETWEEN 1 AND 365),
    ADD COLUMN reminder_max         INTEGER NOT NULL DEFAULT 3 CHECK (reminder_max BETWEEN 1 AND 10);

-- A reminder's email (subject and text) is a workflow text of its own
-- kind, per language; a language without one sends the standard reminder.
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body'));

-- Lets a reminder's (tenant_id, invoice_id) point at an invoice of the
-- same shop only.
ALTER TABLE invoices ADD CONSTRAINT invoices_tenant_id_key UNIQUE (tenant_id, id);

-- The reminders sent for an invoice, numbered from 1; manual ones were
-- sent by hand. What was sent is the invoice's, so nothing of it is copied.
CREATE TABLE invoice_reminders (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    invoice_id UUID        NOT NULL,
    number     INTEGER     NOT NULL CHECK (number >= 1),
    sent_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    manual     BOOLEAN     NOT NULL DEFAULT FALSE,
    UNIQUE (invoice_id, number),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE RESTRICT
);
ALTER TABLE invoice_reminders ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_reminders FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_reminders
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Daily: send the reminders late invoices are due.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('invoice_reminders', TRUE, 1440)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'invoice_reminders';
DROP TABLE invoice_reminders;
ALTER TABLE invoices DROP CONSTRAINT invoices_tenant_id_key;
DELETE FROM invoice_workflow_texts WHERE kind <> 'payment';
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check CHECK (kind = 'payment');
ALTER TABLE invoice_workflows
    DROP COLUMN reminders_on,
    DROP COLUMN reminder_first_days,
    DROP COLUMN reminder_repeat_days,
    DROP COLUMN reminder_max;
