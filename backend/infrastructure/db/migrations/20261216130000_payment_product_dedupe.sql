-- +goose Up

-- A payment on a sales invoice or an incoming document can be recorded
-- by more than one source: a bookkeeping import, an order rule, a bank
-- match, typed in. A source records a payment once: the id it gave the
-- payment goes into external_refs (entity invoice_payment or
-- incoming_payment), so a later run of it, or another source, finds the
-- payment stored already (domain/paydedupe).
ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier', 'incoming_document', 'invoice', 'invoice_payment', 'incoming_payment'));

-- A product can reach the shop from a web shop's catalogue, a purchase
-- line or by hand. Before a source stores a SKU it looks for the same one
-- here by its SKU code as codes compare (party_key: letters and digits,
-- upper-cased) or its barcode as GTINs compare: gtin_key() writes an
-- EAN-8, UPC-A, EAN-13 or GTIN-14 as 14 digits (the application also
-- checks the check digit, domain/pms GTINKey), '' for anything else. The
-- indexes keep the lookup of a batch's keys an index scan. A source's
-- product ids stay in product_channel_listings (per connection).
-- +goose StatementBegin
CREATE FUNCTION gtin_key(v TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN btrim(coalesce(v, '')) ~ '^([0-9]{8}|[0-9]{12,14})$' THEN lpad(btrim(v), 14, '0') ELSE '' END;
-- +goose StatementEnd

CREATE INDEX skus_code_key_idx ON skus (tenant_id, party_key(sku_code));
CREATE INDEX skus_gtin_key_idx ON skus (tenant_id, gtin_key(barcode)) WHERE barcode <> '';
CREATE INDEX barcode_aliases_gtin_key_idx ON barcode_aliases (tenant_id, gtin_key(code)) WHERE units_per_scan = 1;

-- +goose Down
DROP INDEX barcode_aliases_gtin_key_idx;
DROP INDEX skus_gtin_key_idx;
DROP INDEX skus_code_key_idx;
DROP FUNCTION gtin_key(TEXT);
DELETE FROM external_refs WHERE entity IN ('invoice_payment', 'incoming_payment');
ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier', 'incoming_document', 'invoice'));
