-- +goose Up

-- A quote is known by its number and customer; what was its name becomes
-- an optional reference text. It gets a date and an expiry date of its own,
-- and says whether its prices include VAT (the shop's setting so far).
ALTER TABLE quotes RENAME COLUMN name TO reference_text;
ALTER TABLE quotes DROP CONSTRAINT IF EXISTS quotes_name_check;
ALTER TABLE quotes ADD COLUMN quote_date DATE;
UPDATE quotes SET quote_date = created_at::date;
ALTER TABLE quotes ALTER COLUMN quote_date SET NOT NULL;
ALTER TABLE quotes ADD COLUMN valid_until DATE CHECK (valid_until IS NULL OR valid_until >= quote_date);
ALTER TABLE quotes ADD COLUMN prices_include_tax BOOLEAN NOT NULL DEFAULT TRUE;
SELECT set_config('app.current_tenant', 'bypass_rls', true);
UPDATE quotes q SET prices_include_tax = s.prices_include_tax FROM tenant_settings s WHERE s.tenant_id = q.tenant_id;

-- The customer's own reference for an order, such as their PO number.
ALTER TABLE sales_orders ADD COLUMN customer_reference TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sales_orders DROP COLUMN customer_reference;
ALTER TABLE quotes DROP COLUMN prices_include_tax;
ALTER TABLE quotes DROP COLUMN valid_until;
ALTER TABLE quotes DROP COLUMN quote_date;
UPDATE quotes SET reference_text = 'Quote' WHERE btrim(reference_text) = '';
ALTER TABLE quotes RENAME COLUMN reference_text TO name;
ALTER TABLE quotes ADD CONSTRAINT quotes_name_check CHECK (length(btrim(name)) > 0);
