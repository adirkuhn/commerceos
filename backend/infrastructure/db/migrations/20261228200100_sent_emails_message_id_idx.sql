-- +goose NO TRANSACTION
-- +goose Up

-- A read receipt finds the saved message it is about by its Message-ID.
CREATE INDEX CONCURRENTLY IF NOT EXISTS sent_emails_message_id_idx
    ON sent_emails (tenant_id, message_id) WHERE message_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS sent_emails_message_id_idx;
