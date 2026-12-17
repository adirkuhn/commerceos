-- +goose Up

-- The invoices an order rule issued without recording its order's payment
-- (#121) are found by the rule's failures: few, so a small index of them
-- keeps the Today page's count and the invoice list's filter cheap.
CREATE INDEX sales_order_activities_rule_failed_idx ON sales_order_activities (tenant_id, sales_order_id)
    WHERE activity_type = 'invoice_rule_failed';

-- +goose Down
DROP INDEX IF EXISTS sales_order_activities_rule_failed_idx;
