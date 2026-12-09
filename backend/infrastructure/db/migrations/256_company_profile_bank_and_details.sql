-- +goose Up

-- Bank details beyond the IBAN, the website, the legal form and the Dutch
-- small business scheme (KOR) -- what invoices and VAT returns need from
-- the seller. See domain/settings/company_profile.go.
ALTER TABLE company_profiles
    ADD COLUMN bank_account_name     TEXT    NOT NULL DEFAULT '',
    ADD COLUMN bic                   TEXT    NOT NULL DEFAULT '',
    ADD COLUMN website               TEXT    NOT NULL DEFAULT '',
    ADD COLUMN legal_form            TEXT    NOT NULL DEFAULT '',
    ADD COLUMN small_business_scheme BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE company_profiles
    DROP COLUMN bank_account_name,
    DROP COLUMN bic,
    DROP COLUMN website,
    DROP COLUMN legal_form,
    DROP COLUMN small_business_scheme;
