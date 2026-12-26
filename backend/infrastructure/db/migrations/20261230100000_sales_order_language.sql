-- +goose Up

-- The language an order was placed in (#297 part 4): the storefront's
-- checkout language, or the language a WooCommerce shop sends with the
-- order. '' is unknown -- never guessed (not from the country either).
-- Messages about the order fall back to it when the customer has no
-- language of their own, and it fills in an empty customer language.
--
-- A constant default adds the column without rewriting the table; the
-- previous release neither reads nor writes it, so its orders stay ''.
-- The check is added NOT VALID (validated by the next migration) so it
-- does not scan the table under this lock.
ALTER TABLE sales_orders ADD COLUMN language TEXT NOT NULL DEFAULT '';
ALTER TABLE sales_orders
    ADD CONSTRAINT sales_orders_language_check CHECK (language IN ('', 'en', 'nl', 'pt-BR')) NOT VALID;

-- +goose Down
ALTER TABLE sales_orders DROP CONSTRAINT IF EXISTS sales_orders_language_check;
ALTER TABLE sales_orders DROP COLUMN IF EXISTS language;
