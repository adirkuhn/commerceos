-- +goose NO TRANSACTION
-- +goose Up

-- Mail-in (20261221235000_incoming_mail_filters.sql): is a sender's domain a supplier's?
CREATE INDEX CONCURRENTLY IF NOT EXISTS suppliers_mail_domain_idx ON suppliers (tenant_id, mail_domain(email)) WHERE email <> '';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS suppliers_mail_domain_idx;
