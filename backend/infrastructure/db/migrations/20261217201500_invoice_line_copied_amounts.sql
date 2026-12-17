-- +goose Up
-- An invoice line copied from a sales order line keeps the order line's
-- amounts as charged: net_minor (without VAT) and vat_minor, both in the
-- invoice's minor units. They are not derivable: the order rounded its VAT
-- per line (and some lines charged a VAT that is not exactly their code's
-- rate), while quantity x unit price at the code's rate rounds per rate.
-- The invoice's totals are the sum of these when set. NULL (both) is a
-- line typed by hand, or one from before this column: worked out from
-- quantity_milli x unit_price_minor as before, so code that does not know
-- these columns still reads every line.
ALTER TABLE invoice_lines
    ADD COLUMN net_minor BIGINT,
    ADD COLUMN vat_minor BIGINT,
    ADD CONSTRAINT invoice_lines_copied_amounts_both
        CHECK ((net_minor IS NULL) = (vat_minor IS NULL));

-- +goose Down
ALTER TABLE invoice_lines
    DROP CONSTRAINT IF EXISTS invoice_lines_copied_amounts_both,
    DROP COLUMN IF EXISTS vat_minor,
    DROP COLUMN IF EXISTS net_minor;
