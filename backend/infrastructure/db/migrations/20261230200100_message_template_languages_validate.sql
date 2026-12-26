-- +goose Up

-- Validates the checks 20261230200000 added NOT VALID; this takes only a
-- lock that lets writes go on while the table is scanned.
ALTER TABLE message_templates VALIDATE CONSTRAINT message_templates_text_language_check;
ALTER TABLE message_templates VALIDATE CONSTRAINT message_templates_translations_check;

-- +goose Down
SELECT 1;
