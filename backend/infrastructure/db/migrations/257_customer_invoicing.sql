-- +goose Up

-- How a customer is invoiced (domain/customers/invoicing.go). Invoices go
-- to the existing billing_email; these only add what it cannot say.
-- payment_term_days NULL and document_language '' use the shop's default.
ALTER TABLE customers
    ADD COLUMN invoice_attention TEXT NOT NULL DEFAULT '',
    ADD COLUMN reminder_email    TEXT NOT NULL DEFAULT '',
    ADD COLUMN iban              TEXT NOT NULL DEFAULT '',
    ADD COLUMN payment_term_days INTEGER CHECK (payment_term_days BETWEEN 0 AND 365),
    ADD COLUMN document_language TEXT NOT NULL DEFAULT ''
        CHECK (document_language IN ('', 'en', 'nl', 'pt-BR'));

-- +goose Down
ALTER TABLE customers
    DROP COLUMN invoice_attention,
    DROP COLUMN reminder_email,
    DROP COLUMN iban,
    DROP COLUMN payment_term_days,
    DROP COLUMN document_language;
