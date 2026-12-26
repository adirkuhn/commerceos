-- +goose Up

-- The language a customer's message went in (#297 part 4): the Sent list
-- shows it. '' for a message sent before languages were kept, or by the
-- previous release while this one rolls out (it does not name the column).
ALTER TABLE sent_emails ADD COLUMN language TEXT NOT NULL DEFAULT '';
ALTER TABLE sent_emails
    ADD CONSTRAINT sent_emails_language_check CHECK (language IN ('', 'en', 'nl', 'pt-BR')) NOT VALID;

-- The language staff chose on the packing review screen for the message
-- to the customer ('' none: the customer's, the order's, the shop's).
-- "Send again" sends it in the same language.
ALTER TABLE packing_sessions ADD COLUMN customer_message_language TEXT NOT NULL DEFAULT '';
ALTER TABLE packing_sessions
    ADD CONSTRAINT packing_sessions_customer_message_language_check
        CHECK (customer_message_language IN ('', 'en', 'nl', 'pt-BR')) NOT VALID;

-- +goose Down
ALTER TABLE packing_sessions DROP CONSTRAINT IF EXISTS packing_sessions_customer_message_language_check;
ALTER TABLE packing_sessions DROP COLUMN IF EXISTS customer_message_language;
ALTER TABLE sent_emails DROP CONSTRAINT IF EXISTS sent_emails_language_check;
ALTER TABLE sent_emails DROP COLUMN IF EXISTS language;
