-- +goose Up

-- Stock in the books: from stock_from on, each day's stock movements post
-- their value (cost of sales, goods received on a purchase order, write-
-- offs and counts) as one journal entry, and a purchase invoice for goods
-- received clears goods received. NULL: the shop does not keep its stock
-- value in the books.
ALTER TABLE bookkeeping_settings ADD COLUMN stock_from DATE;

-- A restock puts back what a sale's movement took out: it values at that
-- sale's cost. NULL for every other movement.
ALTER TABLE stock_movements ADD COLUMN reverses_movement_id UUID REFERENCES stock_movements (id) ON DELETE SET NULL;
CREATE INDEX stock_movements_reverses_idx ON stock_movements (reverses_movement_id) WHERE reverses_movement_id IS NOT NULL;
CREATE INDEX stock_movements_tenant_occurred_idx ON stock_movements (tenant_id, occurred_at);

ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day'));

-- +goose Down
DELETE FROM posting_problems WHERE source_type = 'stock_day';
ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction'));
DROP INDEX stock_movements_tenant_occurred_idx;
DROP INDEX stock_movements_reverses_idx;
ALTER TABLE stock_movements DROP COLUMN reverses_movement_id;
ALTER TABLE bookkeeping_settings DROP COLUMN stock_from;
