-- +goose Up

-- A sales invoice can reach the shop from more than one source: made
-- here (by hand, from an order or a recurring invoice), typed in as made
-- elsewhere, or a bookkeeping import. Before the import stores one it
-- looks for an invoice already here with the same number as numbers
-- compare (letters and digits, upper-cased: party_key, as in
-- domain/invoices NumberKey), so the lookup of a batch's numbers is an
-- index scan. The id a source gave an invoice that has no column of its
-- own for it (one merged away) goes into external_refs.
CREATE INDEX invoices_number_key_idx ON invoices (tenant_id, party_key(number)) WHERE number <> '';

ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier', 'incoming_document', 'invoice'));

-- +goose Down
DELETE FROM external_refs WHERE entity = 'invoice';
ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier', 'incoming_document'));
DROP INDEX invoices_number_key_idx;
