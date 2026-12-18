-- +goose Up

-- The customers the company-name repair would fill (issue #146): no
-- company name, a billing company. Partial, so it stays small, and the
-- Customers page can ask for the count every time it opens without
-- scanning every customer. Only an index: the previous release runs
-- unchanged on this database.
CREATE INDEX IF NOT EXISTS customers_company_name_from_billing_idx ON customers (tenant_id)
    WHERE btrim(company_name) = '' AND btrim(billing_company) <> '';

-- +goose Down
DROP INDEX IF EXISTS customers_company_name_from_billing_idx;
