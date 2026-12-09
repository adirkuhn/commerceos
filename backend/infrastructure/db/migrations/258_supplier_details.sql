-- +goose Up

-- What incoming invoices and payments need from a supplier: its address
-- (country stays in suppliers.country), tax ids and bank account. See
-- domain/suppliers/details.go.
ALTER TABLE suppliers
    ADD COLUMN address_1  TEXT NOT NULL DEFAULT '',
    ADD COLUMN address_2  TEXT NOT NULL DEFAULT '',
    ADD COLUMN postcode   TEXT NOT NULL DEFAULT '',
    ADD COLUMN city       TEXT NOT NULL DEFAULT '',
    ADD COLUMN vat_number TEXT NOT NULL DEFAULT '',
    ADD COLUMN kvk_number TEXT NOT NULL DEFAULT '',
    ADD COLUMN iban       TEXT NOT NULL DEFAULT '',
    ADD COLUMN bic        TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE suppliers
    DROP COLUMN address_1,
    DROP COLUMN address_2,
    DROP COLUMN postcode,
    DROP COLUMN city,
    DROP COLUMN vat_number,
    DROP COLUMN kvk_number,
    DROP COLUMN iban,
    DROP COLUMN bic;
