-- +goose NO TRANSACTION
-- +goose Up

-- The invoices reopened from issued (#281: drafts that keep their number)
-- by date: filing a VAT return or closing a year looks for them in its
-- days. Few rows ever match, so the index stays small.
CREATE INDEX CONCURRENTLY IF NOT EXISTS invoices_kept_number_idx
    ON invoices (tenant_id, issue_date) WHERE status = 'draft' AND number <> '';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS invoices_kept_number_idx;
