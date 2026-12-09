-- +goose Up

-- Incoming documents (domain/incoming): purchase invoices and receipts to
-- pay and book, and general documents to keep. A draft is filled in; a
-- booked one is fixed. Totals are worked out from the lines, never stored.
-- A purchase invoice uploaded on a purchase order is the same record as
-- that order's receiving (receiving_record_id): its file stays there.
CREATE TABLE incoming_documents (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    kind                TEXT        NOT NULL CHECK (kind IN ('purchase_invoice', 'receipt', 'general')),
    status              TEXT        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'booked')),
    supplier_id         UUID        REFERENCES suppliers (id) ON DELETE RESTRICT,
    reference           TEXT        NOT NULL DEFAULT '',
    document_date       DATE,
    due_date            DATE,
    currency            TEXT        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    prices_include_tax  BOOLEAN     NOT NULL DEFAULT FALSE,
    notes               TEXT        NOT NULL DEFAULT '',
    receiving_record_id UUID        REFERENCES receiving_records (id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (due_date IS NULL OR document_date IS NULL OR due_date >= document_date),
    CHECK (status = 'draft' OR document_date IS NOT NULL),
    CHECK (status = 'draft' OR kind <> 'purchase_invoice' OR (supplier_id IS NOT NULL AND reference <> ''))
);

CREATE INDEX incoming_documents_tenant_created_idx ON incoming_documents (tenant_id, created_at DESC);
CREATE INDEX incoming_documents_supplier_idx ON incoming_documents (tenant_id, supplier_id, document_date) WHERE supplier_id IS NOT NULL;
-- A receiving is one purchase invoice.
CREATE UNIQUE INDEX incoming_documents_receiving_idx ON incoming_documents (receiving_record_id) WHERE receiving_record_id IS NOT NULL;

-- A line's category is one of its shop's cost, expense or asset accounts.
-- +goose StatementBegin
CREATE FUNCTION line_category_is_cost() RETURNS trigger AS $$
BEGIN
    IF NEW.ledger_account_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM ledger_accounts a
        WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.ledger_account_id
          AND a.type IN ('expenses', 'cost_of_sales', 'fixed_assets')) THEN
        RAISE EXCEPTION 'LINE_CATEGORY_NOT_COST' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- vat_rate_basis_points keeps the VAT code's rate as it was on the
-- document: the code may change later, the document must not.
CREATE TABLE incoming_document_lines (
    id                    UUID    PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             UUID    NOT NULL,
    document_id           UUID    NOT NULL REFERENCES incoming_documents (id) ON DELETE CASCADE,
    position              INTEGER NOT NULL,
    description           TEXT    NOT NULL DEFAULT '',
    quantity_milli        BIGINT  NOT NULL,
    unit_price_minor      BIGINT  NOT NULL,
    vat_code_id           UUID    REFERENCES vat_codes (id) ON DELETE RESTRICT,
    vat_rate_basis_points INTEGER NOT NULL DEFAULT 0 CHECK (vat_rate_basis_points BETWEEN 0 AND 10000),
    ledger_account_id     UUID,
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX incoming_document_lines_document_idx ON incoming_document_lines (document_id, position);
CREATE TRIGGER incoming_document_lines_category BEFORE INSERT OR UPDATE OF ledger_account_id ON incoming_document_lines
    FOR EACH ROW EXECUTE FUNCTION line_category_is_cost();

-- Money paid for a document; negative when paid back.
CREATE TABLE incoming_document_payments (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    document_id  UUID        NOT NULL REFERENCES incoming_documents (id) ON DELETE RESTRICT,
    paid_on      DATE        NOT NULL,
    amount_minor BIGINT      NOT NULL CHECK (amount_minor <> 0),
    note         TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX incoming_document_payments_document_idx ON incoming_document_payments (document_id, paid_on);

-- A document's own files, kept in file storage. sha256 finds the same
-- file uploaded twice.
CREATE TABLE incoming_document_attachments (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    document_id  UUID        NOT NULL REFERENCES incoming_documents (id) ON DELETE CASCADE,
    file_name    TEXT        NOT NULL,
    content_type TEXT        NOT NULL,
    size_bytes   BIGINT      NOT NULL CHECK (size_bytes > 0),
    sha256       TEXT        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    url          TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX incoming_document_attachments_document_idx ON incoming_document_attachments (document_id, created_at);
CREATE INDEX incoming_document_attachments_sha_idx ON incoming_document_attachments (tenant_id, sha256);

ALTER TABLE incoming_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_documents FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_documents
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE incoming_document_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_document_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_document_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE incoming_document_payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_document_payments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_document_payments
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE incoming_document_attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_document_attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_document_attachments
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE incoming_document_attachments;
DROP TABLE incoming_document_payments;
DROP TABLE incoming_document_lines;
DROP FUNCTION line_category_is_cost();
DROP TABLE incoming_documents;
