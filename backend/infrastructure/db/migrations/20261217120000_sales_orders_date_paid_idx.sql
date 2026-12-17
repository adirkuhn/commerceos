-- +goose Up

-- The orders paid in a range of days: what a provider's payout covers
-- (banking_match_repo.go, providerPaidIn). An order without a paid date
-- is read by its order date, along sales_orders_tenant_occurred_idx.
CREATE INDEX sales_orders_date_paid_idx ON sales_orders (tenant_id, date_paid) WHERE date_paid IS NOT NULL;

-- +goose Down
DROP INDEX sales_orders_date_paid_idx;
