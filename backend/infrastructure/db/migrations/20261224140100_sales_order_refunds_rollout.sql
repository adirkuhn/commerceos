-- +goose Up

-- While a release older than sales_order_refunds still ran after that
-- table's migration, a refund in packing flagged its order for a manual
-- refund (needs_manual_refund_review) and added to the line's refunded
-- totals without making a refund row. Each such line gets an open refund
-- for what its refund rows do not cover yet, as the table's own backfill
-- did, so the "refund to pay" filter finds the order. Run again, it finds
-- every line covered and adds nothing. Invoices are left as they are.
INSERT INTO sales_order_refunds (tenant_id, sales_order_id, line_item_id, item_name, quantity, amount_minor_units, currency_code, state)
SELECT li.tenant_id, li.sales_order_id, li.id, LEFT(li.name, 500),
       li.refunded_quantity - COALESCE(r.quantity, 0),
       GREATEST(li.refunded_amount_minor_units - COALESCE(r.amount, 0), 0),
       so.currency_code, 'open'
FROM sales_order_line_items li
JOIN sales_orders so ON so.id = li.sales_order_id AND so.tenant_id = li.tenant_id
LEFT JOIN (
    SELECT line_item_id, SUM(quantity) AS quantity, SUM(amount_minor_units) AS amount
    FROM sales_order_refunds
    WHERE line_item_id IS NOT NULL
    GROUP BY line_item_id
) r ON r.line_item_id = li.id
WHERE so.needs_manual_refund_review
  AND li.refunded_quantity > COALESCE(r.quantity, 0);

-- +goose Down
-- The refunds stay: they may have been paid back since.
SELECT 1;
