-- +goose Up

-- Sales invoices (domain/invoices). A draft is edited freely; issuing
-- numbers it, dates it and freezes bill_to_* -- an invoice must keep
-- saying what it said when sent, whatever happens to the customer later.
-- Totals are worked out from the lines, never stored.
CREATE TABLE invoices (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    number              TEXT        NOT NULL DEFAULT '',
    status              TEXT        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'issued')),
    customer_id         UUID        REFERENCES customers (id) ON DELETE SET NULL,
    sales_order_id      UUID        REFERENCES sales_orders (id) ON DELETE SET NULL,
    bill_to_name        TEXT        NOT NULL DEFAULT '',
    bill_to_attention   TEXT        NOT NULL DEFAULT '',
    bill_to_address_1   TEXT        NOT NULL DEFAULT '',
    bill_to_address_2   TEXT        NOT NULL DEFAULT '',
    bill_to_postcode    TEXT        NOT NULL DEFAULT '',
    bill_to_city        TEXT        NOT NULL DEFAULT '',
    bill_to_country     TEXT        NOT NULL DEFAULT '',
    bill_to_email       TEXT        NOT NULL DEFAULT '',
    bill_to_vat_number  TEXT        NOT NULL DEFAULT '',
    reference           TEXT        NOT NULL DEFAULT '',
    currency            TEXT        NOT NULL,
    prices_include_tax  BOOLEAN     NOT NULL DEFAULT FALSE,
    language            TEXT        NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'nl', 'pt-BR')),
    issue_date          DATE,
    due_date            DATE,
    payment_term_days   INTEGER     NOT NULL DEFAULT 14 CHECK (payment_term_days BETWEEN 0 AND 365),
    notes               TEXT        NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((status = 'draft') = (number = '')),
    CHECK (status = 'draft' OR (issue_date IS NOT NULL AND due_date IS NOT NULL))
);

CREATE UNIQUE INDEX invoices_tenant_number_idx ON invoices (tenant_id, number) WHERE number <> '';
-- An order is invoiced once.
CREATE UNIQUE INDEX invoices_tenant_sales_order_idx ON invoices (tenant_id, sales_order_id) WHERE sales_order_id IS NOT NULL;
CREATE INDEX invoices_tenant_created_idx ON invoices (tenant_id, created_at DESC);
CREATE INDEX invoices_customer_idx ON invoices (customer_id) WHERE customer_id IS NOT NULL;

-- vat_rate_basis_points keeps the VAT code's rate as it was on the
-- invoice: the code may change later, the invoice must not.
CREATE TABLE invoice_lines (
    id                    UUID    PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             UUID    NOT NULL,
    invoice_id            UUID    NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    position              INTEGER NOT NULL,
    description           TEXT    NOT NULL DEFAULT '',
    quantity_milli        BIGINT  NOT NULL CHECK (quantity_milli <> 0),
    unit_price_minor      BIGINT  NOT NULL,
    vat_code_id           UUID    REFERENCES vat_codes (id) ON DELETE RESTRICT,
    vat_rate_basis_points INTEGER NOT NULL DEFAULT 0 CHECK (vat_rate_basis_points BETWEEN 0 AND 10000),
    product_id            UUID    REFERENCES products (id) ON DELETE SET NULL,
    sku_id                UUID    REFERENCES skus (id) ON DELETE SET NULL,
    ledger_account_id     UUID    REFERENCES ledger_accounts (id) ON DELETE RESTRICT
);

CREATE INDEX invoice_lines_invoice_idx ON invoice_lines (invoice_id, position);

-- The last number taken in each year's series.
CREATE TABLE invoice_number_counters (
    tenant_id UUID    NOT NULL,
    year      INTEGER NOT NULL,
    last      INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, year)
);

ALTER TABLE invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoices
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE invoice_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE invoice_number_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_number_counters FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_number_counters
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE invoice_number_counters;
DROP TABLE invoice_lines;
DROP TABLE invoices;
