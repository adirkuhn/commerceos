-- +goose Up
-- Order lines added after their order's invoice was issued (#337), one row
-- a line: on the draft credit note of the order's refunds (credited), on no
-- document and the shop told (to_invoice), or waiting for a refund still
-- to get its credit note.
CREATE TABLE invoice_added_lines (
    tenant_id      UUID        NOT NULL,
    line_item_id   UUID        PRIMARY KEY REFERENCES sales_order_line_items(id) ON DELETE CASCADE,
    sales_order_id UUID        NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    invoice_id     UUID        NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
    state          TEXT        NOT NULL CHECK (state IN ('waiting', 'credited', 'to_invoice')),
    credit_note_id UUID        REFERENCES invoices(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_invoice_added_lines_invoice ON invoice_added_lines (tenant_id, invoice_id, state);
CREATE INDEX idx_invoice_added_lines_credit_note ON invoice_added_lines (credit_note_id) WHERE credit_note_id IS NOT NULL;

ALTER TABLE invoice_added_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_added_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_added_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE invoice_added_lines;
