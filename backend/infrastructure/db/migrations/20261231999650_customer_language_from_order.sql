-- +goose Up
-- #386: a customer's language follows the language they choose in the
-- shop (their orders') until staff set one by hand. True: it came from an
-- order and may follow the next. A language already set counts as set by
-- staff (false); an empty one is filled by the next order either way.
ALTER TABLE customers
    ADD COLUMN document_language_from_order BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE customers DROP COLUMN document_language_from_order;
