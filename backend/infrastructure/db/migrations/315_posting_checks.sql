-- +goose Up
-- When the posting service last brought each document in line with its
-- postings. A catch-up of changed documents looks only at those never
-- checked, touched since (the document's own timestamps), or with a
-- posting problem; a sync that finds nothing to do still counts, which
-- the journal entries alone cannot tell.
CREATE TABLE posting_checks (
    tenant_id   UUID        NOT NULL,
    source_type TEXT        NOT NULL CHECK (source_type IN ('sales_invoice', 'incoming_document', 'invoice_payment',
                    'incoming_payment', 'bank_transaction', 'stock_day', 'fixed_asset', 'asset_depreciation', 'asset_disposal')),
    source_id   UUID        NOT NULL,
    checked_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, source_type, source_id)
);

ALTER TABLE posting_checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE posting_checks FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON posting_checks
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Documents posted so far count as checked when they were last posted;
-- one changed since then is looked at by the next catch-up.
INSERT INTO posting_checks (tenant_id, source_type, source_id, checked_at)
SELECT tenant_id, source_type, source_id, max(created_at)
FROM journal_entries
WHERE source_type IN ('sales_invoice', 'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction',
    'stock_day', 'fixed_asset', 'asset_depreciation', 'asset_disposal')
GROUP BY tenant_id, source_type, source_id;

-- +goose Down
DROP TABLE posting_checks;
