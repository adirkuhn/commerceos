-- +goose Up

-- Validates the checks 20261230200200 added NOT VALID.
ALTER TABLE sent_emails VALIDATE CONSTRAINT sent_emails_language_check;
ALTER TABLE packing_sessions VALIDATE CONSTRAINT packing_sessions_customer_message_language_check;

-- +goose Down
SELECT 1;
