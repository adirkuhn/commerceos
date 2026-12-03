-- +goose Up

-- What reading an incoming document's file did to it (domain/incoming
-- Recognition): which fields it filled in and how sure it is of each
-- (marks), which the user changed since (touched, never filled again),
-- and what the file says about its sender, to make a supplier of. The
-- values themselves live on the document only.
CREATE TABLE incoming_recognitions (
    document_id        UUID        PRIMARY KEY REFERENCES incoming_documents (id) ON DELETE CASCADE,
    tenant_id          UUID        NOT NULL,
    status             TEXT        NOT NULL CHECK (status IN ('pending', 'done', 'failed', 'unreadable')),
    source             TEXT        NOT NULL DEFAULT '' CHECK (source IN ('', 'e_invoice', 'text', 'ocr', 'ai')),
    error_code         TEXT        NOT NULL DEFAULT '',
    marks              JSONB       NOT NULL DEFAULT '{}',
    touched            TEXT[]      NOT NULL DEFAULT '{}',
    supplier           JSONB       NOT NULL DEFAULT '{}',
    read_total_minor   BIGINT,
    memory_document_id UUID        REFERENCES incoming_documents (id) ON DELETE SET NULL,
    read_at            TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- What a supplier's booked documents of a kind were booked with: per line
-- description (description_key), and '' for what they usually get.
CREATE TABLE supplier_memories (
    tenant_id         UUID        NOT NULL,
    supplier_id       UUID        NOT NULL REFERENCES suppliers (id) ON DELETE CASCADE,
    kind              TEXT        NOT NULL CHECK (kind IN ('purchase_invoice', 'receipt')),
    description_key   TEXT        NOT NULL CHECK (char_length(description_key) <= 120),
    ledger_account_id UUID,
    vat_code_id       UUID        REFERENCES vat_codes (id) ON DELETE CASCADE,
    document_id       UUID        REFERENCES incoming_documents (id) ON DELETE SET NULL,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, supplier_id, kind, description_key),
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE CASCADE,
    CHECK (ledger_account_id IS NOT NULL OR vat_code_id IS NOT NULL)
);

CREATE TRIGGER supplier_memories_category BEFORE INSERT OR UPDATE OF ledger_account_id ON supplier_memories
    FOR EACH ROW EXECUTE FUNCTION line_category_is_cost();

-- A supplier's payment term sets an incoming document's due date; its
-- default category is the lines' when nothing else says.
ALTER TABLE suppliers
    ADD COLUMN payment_term_days         INT CHECK (payment_term_days BETWEEN 0 AND 365),
    ADD COLUMN default_ledger_account_id UUID,
    ADD FOREIGN KEY (tenant_id, default_ledger_account_id) REFERENCES ledger_accounts (tenant_id, id)
        ON DELETE SET NULL (default_ledger_account_id);

-- +goose StatementBegin
CREATE FUNCTION supplier_default_category_is_cost() RETURNS trigger AS $$
BEGIN
    IF NEW.default_ledger_account_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM ledger_accounts a
        WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.default_ledger_account_id
          AND a.type IN ('expenses', 'cost_of_sales', 'fixed_assets')) THEN
        RAISE EXCEPTION 'LINE_CATEGORY_NOT_COST' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER suppliers_default_category BEFORE INSERT OR UPDATE OF default_ledger_account_id ON suppliers
    FOR EACH ROW EXECUTE FUNCTION supplier_default_category_is_cost();

ALTER TABLE incoming_recognitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_recognitions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_recognitions
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE supplier_memories ENABLE ROW LEVEL SECURITY;
ALTER TABLE supplier_memories FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON supplier_memories
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TRIGGER suppliers_default_category ON suppliers;
DROP FUNCTION supplier_default_category_is_cost();
ALTER TABLE suppliers DROP COLUMN default_ledger_account_id, DROP COLUMN payment_term_days;
DROP TABLE supplier_memories;
DROP TABLE incoming_recognitions;
