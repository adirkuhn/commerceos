-- +goose Up

-- A refund is one record per refunded part of an order line (#295): what
-- the customer is owed back for it, and whether it was paid back. A
-- refund in packing ("refund instead") makes one; the line keeps its
-- refunded_quantity / refunded_amount_minor_units totals as before.
--
-- quantity is in the line's own units (sales_order_line_items.quantity).
-- amount_minor_units is what the customer is owed, VAT included, in the
-- order's currency. state is open until the money is paid back (by hand
-- or through the payment provider), then paid with paid_on and,
-- optionally, the provider's or bank's reference.
--
-- source_change_id is the staged pick or pack scan the refund came from:
-- replaying the same change never makes a second refund. NULL for
-- refunds read in from before this table (the backfill below).
--
-- invoice_id, credit_note_id and invoice_payment_id link the refund to
-- the order's invoice, the credit note made for it and the negative
-- invoice payment that records it paid back; they are filled in by
-- invoicing. An invoice payment belongs to at most one refund.
CREATE TABLE sales_order_refunds (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID        NOT NULL,
    sales_order_id     UUID        NOT NULL REFERENCES sales_orders (id) ON DELETE CASCADE,
    line_item_id       UUID        REFERENCES sales_order_line_items (id) ON DELETE SET NULL,
    item_name          TEXT        NOT NULL DEFAULT '' CHECK (char_length(item_name) <= 500),
    quantity           BIGINT      NOT NULL CHECK (quantity > 0),
    amount_minor_units BIGINT      NOT NULL CHECK (amount_minor_units >= 0),
    currency_code      TEXT        NOT NULL,
    state              TEXT        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'paid')),
    reason             TEXT        NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
    paid_on            DATE,
    reference          TEXT        NOT NULL DEFAULT '' CHECK (char_length(reference) <= 200),
    source_change_id   UUID,
    invoice_id         UUID,
    credit_note_id     UUID,
    invoice_payment_id UUID        REFERENCES invoice_payments (id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((state = 'paid') = (paid_on IS NOT NULL)),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE SET NULL (invoice_id),
    FOREIGN KEY (tenant_id, credit_note_id) REFERENCES invoices (tenant_id, id) ON DELETE SET NULL (credit_note_id)
);

CREATE INDEX sales_order_refunds_order_idx ON sales_order_refunds (sales_order_id, created_at);
CREATE INDEX sales_order_refunds_open_idx ON sales_order_refunds (tenant_id, sales_order_id) WHERE state = 'open';
CREATE UNIQUE INDEX sales_order_refunds_source_change_key ON sales_order_refunds (tenant_id, source_change_id) WHERE source_change_id IS NOT NULL;
CREATE UNIQUE INDEX sales_order_refunds_invoice_payment_key ON sales_order_refunds (invoice_payment_id) WHERE invoice_payment_id IS NOT NULL;
CREATE INDEX sales_order_refunds_line_item_idx ON sales_order_refunds (line_item_id) WHERE line_item_id IS NOT NULL;
CREATE INDEX sales_order_refunds_invoice_idx ON sales_order_refunds (invoice_id) WHERE invoice_id IS NOT NULL;
CREATE INDEX sales_order_refunds_credit_note_idx ON sales_order_refunds (credit_note_id) WHERE credit_note_id IS NOT NULL;

ALTER TABLE sales_order_refunds ENABLE ROW LEVEL SECURITY;
ALTER TABLE sales_order_refunds FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sales_order_refunds
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Orders refunded before this table was there: an order still flagged
-- for a manual refund gets one open refund per line it refunded, so the
-- "refund to pay" filter finds it. Invoices are left as they are.
INSERT INTO sales_order_refunds (tenant_id, sales_order_id, line_item_id, item_name, quantity, amount_minor_units, currency_code, state)
SELECT li.tenant_id, li.sales_order_id, li.id, LEFT(li.name, 500), li.refunded_quantity, li.refunded_amount_minor_units, so.currency_code, 'open'
FROM sales_order_line_items li
JOIN sales_orders so ON so.id = li.sales_order_id AND so.tenant_id = li.tenant_id
WHERE so.needs_manual_refund_review AND li.refunded_quantity > 0;

-- +goose Down
DROP TABLE sales_order_refunds;
