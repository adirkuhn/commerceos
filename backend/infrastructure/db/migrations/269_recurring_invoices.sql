-- +goose Up

-- Recurring invoices (domain/invoices.Recurring): the same invoice for a
-- customer on a schedule. What it makes are real, issued invoices.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE recurring_invoices (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID        NOT NULL,
    customer_id        UUID        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    reference          TEXT        NOT NULL DEFAULT '',
    currency           TEXT        NOT NULL,
    prices_include_tax BOOLEAN     NOT NULL DEFAULT FALSE,
    language           TEXT        NOT NULL DEFAULT '' CHECK (language IN ('', 'en', 'nl', 'pt-BR')),
    payment_term_days  INTEGER     CHECK (payment_term_days BETWEEN 0 AND 365),
    notes              TEXT        NOT NULL DEFAULT '',
    layout_id          UUID,
    every              INTEGER     NOT NULL CHECK (every BETWEEN 1 AND 52),
    unit               TEXT        NOT NULL CHECK (unit IN ('week', 'month', 'quarter', 'year')),
    start_date         DATE        NOT NULL,
    next_date          DATE        NOT NULL CHECK (next_date >= start_date),
    end_date           DATE        CHECK (end_date IS NULL OR end_date >= start_date),
    auto_send          BOOLEAN     NOT NULL DEFAULT FALSE,
    active             BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, layout_id) REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id)
);

-- The scheduler's sweep: what is due, across every shop.
CREATE INDEX recurring_invoices_due_idx ON recurring_invoices (next_date) WHERE active;
CREATE INDEX recurring_invoices_tenant_idx ON recurring_invoices (tenant_id, created_at DESC);

CREATE TABLE recurring_invoice_lines (
    recurring_invoice_id UUID    NOT NULL REFERENCES recurring_invoices (id) ON DELETE CASCADE,
    tenant_id            UUID    NOT NULL,
    position             INTEGER NOT NULL,
    description          TEXT    NOT NULL CHECK (length(btrim(description)) > 0),
    quantity_milli       BIGINT  NOT NULL CHECK (quantity_milli <> 0),
    unit_price_minor     BIGINT  NOT NULL,
    vat_code_id          UUID    NOT NULL REFERENCES vat_codes (id) ON DELETE RESTRICT,
    PRIMARY KEY (recurring_invoice_id, position)
);

ALTER TABLE recurring_invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE recurring_invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON recurring_invoices
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE recurring_invoice_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE recurring_invoice_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON recurring_invoice_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The invoices a schedule made; deleting the schedule keeps them.
ALTER TABLE invoices ADD COLUMN recurring_invoice_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_recurring_fkey FOREIGN KEY (tenant_id, recurring_invoice_id)
    REFERENCES recurring_invoices (tenant_id, id) ON DELETE SET NULL (recurring_invoice_id);
CREATE INDEX invoices_recurring_idx ON invoices (recurring_invoice_id) WHERE recurring_invoice_id IS NOT NULL;

-- Hourly: an invoice is made on its date, whatever the hour.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('recurring_invoices', TRUE, 60)
    ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'recurring_invoices';
ALTER TABLE invoices DROP COLUMN recurring_invoice_id;
DROP TABLE IF EXISTS recurring_invoice_lines;
DROP TABLE IF EXISTS recurring_invoices;
