-- +goose NO TRANSACTION
-- +goose Up

-- Mail-in (20261221235000_incoming_mail_filters.sql): did a supplier's document come by mail from this domain before?
CREATE INDEX CONCURRENTLY IF NOT EXISTS incoming_emails_mail_domain_idx ON incoming_emails (tenant_id, mail_domain(sender));

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS incoming_emails_mail_domain_idx;
