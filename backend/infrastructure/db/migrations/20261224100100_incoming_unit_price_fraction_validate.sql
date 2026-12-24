-- +goose Up

-- Validates the check the previous migration added NOT VALID: VALIDATE
-- CONSTRAINT scans the lines under a lock that lets writes go on.
ALTER TABLE incoming_document_lines
    VALIDATE CONSTRAINT incoming_document_lines_unit_price_fraction_e4_check;

-- +goose Down
-- Nothing to undo: the previous migration's Down drops the column and
-- its check.
SELECT 1;
