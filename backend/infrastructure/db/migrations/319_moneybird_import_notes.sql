-- +goose Up
-- A note says what the import set up for the shop (a VAT code it added);
-- a problem is something that did not come in. Only problems count.
ALTER TABLE moneybird_import_problems ADD COLUMN note boolean NOT NULL DEFAULT false;
UPDATE moneybird_import_problems SET note = true WHERE step = 'tax_rates' AND message LIKE 'created VAT code %';

-- +goose Down
ALTER TABLE moneybird_import_problems DROP COLUMN note;
