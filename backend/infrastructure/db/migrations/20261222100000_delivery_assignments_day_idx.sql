-- +goose NO TRANSACTION
-- +goose Up

-- A delivery day's orders include those assigned to a courier for that day
-- (domain/oms.DeliveryRunFilter); idx_delivery_assignments_courier_day
-- leads with the courier, so it can't find a day's assignments.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_delivery_assignments_day ON delivery_assignments (tenant_id, delivery_date);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_delivery_assignments_day;
