-- +goose NO TRANSACTION
-- +goose Up

-- A redelivered event finds the message it already saved (one per key and shop).
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS sent_emails_dedupe_key_idx
    ON sent_emails (tenant_id, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sent_emails_dedupe_key_idx;
