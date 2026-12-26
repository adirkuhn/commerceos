-- +goose Up

-- A message template's words per language (#297 part 4). The template's
-- own columns (subject, body, text_body, design) stay its words in one
-- language, text_language; translations holds the other languages'
-- ({"nl": {"subject", "body", "text_body", "design"}}). A language with no
-- words is missing: a message in it is written in the shop's language.
--
-- The present text of every template becomes its text in the shop's
-- language -- not a word changes. Which built-in templates the shop did
-- not edit get the other languages' built-in words is decided by the
-- application (the built-in words live in code), once per shop.
--
-- The previous release keeps reading and writing the template's own
-- columns only: a template it creates has text_language NULL, read as the
-- shop's language, and translations '{}'. A nullable column and a
-- constant default add without rewriting the table; the checks are added
-- NOT VALID and validated by the next migration.
ALTER TABLE message_templates
    ADD COLUMN text_language TEXT,
    ADD COLUMN translations  JSONB NOT NULL DEFAULT '{}';

ALTER TABLE message_templates
    ADD CONSTRAINT message_templates_text_language_check
        CHECK (text_language IS NULL OR text_language IN ('en', 'nl', 'pt-BR')) NOT VALID,
    ADD CONSTRAINT message_templates_translations_check
        CHECK (jsonb_typeof(translations) = 'object') NOT VALID;

UPDATE message_templates m
SET text_language = COALESCE((SELECT s.language FROM tenant_settings s WHERE s.tenant_id = m.tenant_id), 'en')
WHERE m.text_language IS NULL;

-- +goose Down
ALTER TABLE message_templates
    DROP CONSTRAINT IF EXISTS message_templates_text_language_check,
    DROP CONSTRAINT IF EXISTS message_templates_translations_check,
    DROP COLUMN IF EXISTS text_language,
    DROP COLUMN IF EXISTS translations;
