-- +goose Up

-- A workflow's texts for an invoice with nothing left to pay: the payment
-- text printed under it and the email it is sent with, per language. A
-- language without its own uses the standard paid text.
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body', 'email_subject', 'email_body',
                    'quote_email_subject', 'quote_email_body', 'paid_payment', 'paid_email_subject', 'paid_email_body'));

-- +goose Down
DELETE FROM invoice_workflow_texts WHERE kind IN ('paid_payment', 'paid_email_subject', 'paid_email_body');
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body', 'email_subject', 'email_body',
                    'quote_email_subject', 'quote_email_body'));
