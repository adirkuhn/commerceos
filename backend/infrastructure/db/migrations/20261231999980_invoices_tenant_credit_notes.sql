-- +goose NO TRANSACTION
-- +goose Up

-- A shop's issued credit notes (the invoice state page) were read through
-- invoices_credits_idx, which is on credits_invoice_id alone: the planner
-- walked every shop's credit notes and dropped the other shops' rows one by
-- one. Led by the tenant, so the read starts at the shop. Partial, so it
-- stays as small as the credit notes. invoices_credits_idx stays: lookups
-- of the notes of one invoice use it.
CREATE INDEX CONCURRENTLY IF NOT EXISTS invoices_tenant_credit_notes_idx
    ON invoices (tenant_id, status)
    WHERE credits_invoice_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS invoices_tenant_credit_notes_idx;
