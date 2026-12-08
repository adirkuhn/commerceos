-- +goose Up
-- Lists go newest first by the document's own date, not by when the row
-- was saved (an import saves the newest documents first). Each index
-- matches its list's order, so a page reads straight off it.
-- invoices_tenant_created_idx stays: line usage counts by created_at.
CREATE INDEX invoices_tenant_newest_idx ON invoices
    (tenant_id, issue_date DESC NULLS FIRST, number DESC NULLS FIRST, created_at DESC, id DESC);
CREATE INDEX incoming_documents_tenant_newest_idx ON incoming_documents
    (tenant_id, document_date DESC NULLS FIRST, created_at DESC, id DESC);
DROP INDEX fixed_assets_tenant_idx;
CREATE INDEX fixed_assets_tenant_idx ON fixed_assets
    (tenant_id, purchase_date DESC, created_at DESC, id DESC) WHERE deleted_at IS NULL;
-- The customer list reads every customer, so it sorts without an index.

-- +goose Down
DROP INDEX fixed_assets_tenant_idx;
CREATE INDEX fixed_assets_tenant_idx ON fixed_assets (tenant_id, purchase_date) WHERE deleted_at IS NULL;
DROP INDEX incoming_documents_tenant_newest_idx;
DROP INDEX invoices_tenant_newest_idx;
