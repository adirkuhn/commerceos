-- +goose Up

-- An order rule that issues keeps the invoice as a draft when a line was
-- expected to carry VAT and carries none (issue #68). A shop that sells
-- at 0% on purpose can turn that off per rule (issue #122). On by
-- default: every rule keeps doing what it did. Only added: the previous
-- release still runs on this database, and its rules keep holding.
ALTER TABLE order_invoice_rules
    ADD COLUMN hold_zero_vat BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE order_invoice_rules DROP COLUMN hold_zero_vat;
