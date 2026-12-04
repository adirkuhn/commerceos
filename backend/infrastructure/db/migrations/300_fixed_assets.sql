-- +goose Up

-- A shop's fixed assets (domain/assets): what it bought to use for years,
-- written off straight-line each month over the useful life. What is
-- written off so far and the book value are worked out from the schedule
-- (cost, residual, life, start month), never stored.
--
-- An asset made from a purchase line names that line by its document and
-- position: lines are replaced whenever a draft is saved, so their ids do
-- not last. The asset entry moves the cost off the line's expense account.
-- When that document is deleted the asset keeps going without it (the
-- position alone names nothing then).
-- Deleting an asset hides it (deleted_at); the books reverse its entries.
CREATE TABLE fixed_assets (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id               UUID        NOT NULL,
    name                    TEXT        NOT NULL CHECK (btrim(name) <> ''),
    description             TEXT        NOT NULL DEFAULT '',
    asset_account_id        UUID        NOT NULL,
    depreciation_account_id UUID        NOT NULL,
    expense_account_id      UUID        NOT NULL,
    purchase_date           DATE        NOT NULL,
    cost_minor              BIGINT      NOT NULL CHECK (cost_minor > 0),
    residual_minor          BIGINT      NOT NULL DEFAULT 0 CHECK (residual_minor >= 0 AND residual_minor <= cost_minor),
    life_months             INTEGER     NOT NULL CHECK (life_months BETWEEN 1 AND 1200),
    start_month             DATE        NOT NULL CHECK (start_month = date_trunc('month', start_month)::date
                                            AND start_month >= date_trunc('month', purchase_date)::date),
    incoming_document_id    UUID,
    incoming_line_position  INTEGER,
    disposed_on             DATE        CHECK (disposed_on >= purchase_date),
    proceeds_minor          BIGINT      NOT NULL DEFAULT 0 CHECK (proceeds_minor >= 0),
    proceeds_account_id     UUID,
    deleted_at              TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CHECK (incoming_document_id IS NULL OR incoming_line_position IS NOT NULL),
    CHECK (disposed_on IS NOT NULL OR (proceeds_minor = 0 AND proceeds_account_id IS NULL)),
    CHECK ((proceeds_minor > 0) = (proceeds_account_id IS NOT NULL)),
    CHECK (asset_account_id <> depreciation_account_id AND asset_account_id <> expense_account_id
        AND depreciation_account_id <> expense_account_id),
    FOREIGN KEY (tenant_id, asset_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, depreciation_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, expense_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, proceeds_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (incoming_document_id) REFERENCES incoming_documents (id) ON DELETE SET NULL
);
CREATE INDEX fixed_assets_tenant_idx ON fixed_assets (tenant_id, purchase_date) WHERE deleted_at IS NULL;
-- One asset per purchase line.
CREATE UNIQUE INDEX fixed_assets_line_idx ON fixed_assets (incoming_document_id, incoming_line_position)
    WHERE incoming_document_id IS NOT NULL AND deleted_at IS NULL;

-- One row per month an asset was due to be written off: the source a
-- month's journal entry is posted under (source_type asset_depreciation).
-- The amount is the schedule's, not stored. Rows are added by the books
-- as months come due and stay while their entry does.
CREATE TABLE fixed_asset_months (
    id        UUID NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    tenant_id UUID NOT NULL,
    asset_id  UUID NOT NULL,
    month     DATE NOT NULL CHECK (month = date_trunc('month', month)::date),
    UNIQUE (tenant_id, asset_id, month),
    FOREIGN KEY (tenant_id, asset_id) REFERENCES fixed_assets (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE fixed_assets ENABLE ROW LEVEL SECURITY;
ALTER TABLE fixed_assets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fixed_assets
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE fixed_asset_months ENABLE ROW LEVEL SECURITY;
ALTER TABLE fixed_asset_months FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fixed_asset_months
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day',
    'fixed_asset', 'asset_depreciation', 'asset_disposal'));

-- +goose Down
DELETE FROM posting_problems WHERE source_type IN ('fixed_asset', 'asset_depreciation', 'asset_disposal');
ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day'));
DROP TABLE fixed_asset_months;
DROP TABLE fixed_assets;
