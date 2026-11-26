-- +goose Up

-- A credit note is an invoice that credits another, issued in the same
-- number series. What is left to pay on an invoice is worked out from its
-- lines, its issued credit notes and its payments, never stored.
ALTER TABLE invoices ADD COLUMN credits_invoice_id UUID REFERENCES invoices (id) ON DELETE RESTRICT;
CREATE INDEX invoices_credits_idx ON invoices (credits_invoice_id) WHERE credits_invoice_id IS NOT NULL;

-- Money received for an invoice; negative when paid back.
CREATE TABLE invoice_payments (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    invoice_id   UUID        NOT NULL REFERENCES invoices (id) ON DELETE RESTRICT,
    paid_on      DATE        NOT NULL,
    amount_minor BIGINT      NOT NULL CHECK (amount_minor <> 0),
    note         TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX invoice_payments_invoice_idx ON invoice_payments (invoice_id, paid_on);

ALTER TABLE invoice_payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_payments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_payments
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE invoice_payments;
DROP INDEX invoices_credits_idx;
ALTER TABLE invoices DROP COLUMN credits_invoice_id;
