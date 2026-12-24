-- +goose Up

-- A line's unit price may have 4 decimals (#293): fuel and energy are
-- priced per litre or kWh to 3 or 4. unit_price_minor stays the price
-- rounded half away from zero to the cent, so the previous release reads
-- and writes lines as before; this is only the part below the cent, in
-- ten-thousandths of the currency: 1.879 is 188 and -10. A constant
-- default adds the column without rewriting the table. The check is
-- added NOT VALID, so it does not scan the table under this lock; the
-- next migration validates it.
ALTER TABLE incoming_document_lines
    ADD COLUMN unit_price_fraction_e4 SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE incoming_document_lines
    ADD CONSTRAINT incoming_document_lines_unit_price_fraction_e4_check
    CHECK (unit_price_fraction_e4 BETWEEN -50 AND 50) NOT VALID;

-- +goose Down
ALTER TABLE incoming_document_lines DROP COLUMN unit_price_fraction_e4;
