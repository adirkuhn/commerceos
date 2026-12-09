-- +goose Up

-- Each invoice workflow numbers its invoices by its own format
-- (domain/workflows NumberFormat): {year} and {number:n} between letters,
-- digits and - / . _. The standard format is today's numbering.
ALTER TABLE invoice_workflows ADD COLUMN number_format TEXT NOT NULL DEFAULT '{year}-{number:4}'
    CHECK (length(number_format) BETWEEN 1 AND 40);

-- A number series is a format's: workflows with the same format share it,
-- so their numbers never collide. year is 0 for a format without {year},
-- whose series runs on across years. Today's counters are the standard
-- format's series.
ALTER TABLE invoice_number_counters ADD COLUMN series TEXT NOT NULL DEFAULT '{year}-{number:4}';
ALTER TABLE invoice_number_counters ALTER COLUMN series DROP DEFAULT;
ALTER TABLE invoice_number_counters DROP CONSTRAINT invoice_number_counters_pkey;
ALTER TABLE invoice_number_counters ADD PRIMARY KEY (tenant_id, series, year);

-- The payment text as the invoice was issued with it, so changing its
-- workflow later leaves the invoice as sent. NULL for drafts, credit
-- notes, external invoices, and invoices issued before it was kept:
-- those are shown with their workflow's current text.
ALTER TABLE invoices ADD COLUMN payment_text TEXT
    CHECK (payment_text IS NULL OR (status <> 'draft' AND NOT external AND length(payment_text) <= 4000));

-- +goose Down
ALTER TABLE invoices DROP COLUMN payment_text;
-- Only the standard format's series was counted before.
DELETE FROM invoice_number_counters WHERE series <> '{year}-{number:4}' OR year = 0;
ALTER TABLE invoice_number_counters DROP CONSTRAINT invoice_number_counters_pkey;
ALTER TABLE invoice_number_counters DROP COLUMN series;
ALTER TABLE invoice_number_counters ADD PRIMARY KEY (tenant_id, year);
ALTER TABLE invoice_workflows DROP COLUMN number_format;
