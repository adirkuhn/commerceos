-- +goose Up

-- A customer or supplier can reach the shop from more than one source: a
-- bookkeeping import, a web shop, a document read on arrival, typed in.
-- Before a source stores one it looks for the same party already here by
-- its VAT, KVK or IBAN number or (a customer's) email, as they compare:
-- party_key() keeps only letters and digits, upper-cased (how those
-- numbers are written varies); party_email() trims and lower-cases. The
-- application normalises the same way, and indexes on these expressions
-- keep the lookup of a batch's keys an index scan.
-- +goose StatementBegin
CREATE FUNCTION party_key(v TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN upper(regexp_replace(coalesce(v, ''), '[^A-Za-z0-9]', '', 'g'));
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION party_email(v TEXT) RETURNS TEXT
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN lower(btrim(coalesce(v, '')));
-- +goose StatementEnd

CREATE INDEX customers_vat_key_idx ON customers (tenant_id, party_key(vat_number)) WHERE vat_number <> '';
CREATE INDEX customers_kvk_key_idx ON customers (tenant_id, party_key(kvk_number)) WHERE kvk_number <> '';
CREATE INDEX customers_iban_key_idx ON customers (tenant_id, party_key(iban)) WHERE iban <> '';
-- A customer's email is its own, else its billing address's.
CREATE INDEX customers_email_key_idx ON customers (tenant_id, party_email(COALESCE(NULLIF(email, ''), billing_email)));
CREATE INDEX suppliers_vat_key_idx ON suppliers (tenant_id, party_key(vat_number)) WHERE vat_number <> '';
CREATE INDEX suppliers_kvk_key_idx ON suppliers (tenant_id, party_key(kvk_number)) WHERE kvk_number <> '';
CREATE INDEX suppliers_iban_key_idx ON suppliers (tenant_id, party_key(iban)) WHERE iban <> '';
CREATE INDEX suppliers_email_key_idx ON suppliers (tenant_id, party_email(email)) WHERE email <> '';

-- Merging a party away posts again the entries that name it: they are
-- found by party.
CREATE INDEX journal_lines_customer_idx ON journal_lines (tenant_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX journal_lines_supplier_idx ON journal_lines (tenant_id, supplier_id) WHERE supplier_id IS NOT NULL;
-- ...and the import links that point at it move with it.
CREATE INDEX moneybird_import_links_target_idx ON moneybird_import_links (tenant_id, kind, target_id);

-- external_refs: the id a source gave a stored record (entity, entity_id),
-- one row per source id, so a later run of that source finds the record
-- it delivered, also after the record was linked to one another source
-- stored first, or merged into another. A source's id names one record of
-- a kind: unique per (entity, source, connection_id, external_id).
-- connection_id is '' for a source a shop connects once. Ids a record
-- keeps in a column of its own (a customer's web shop id) or a source
-- keeps itself (the bookkeeping import's links) are not repeated here;
-- here are the ones a record has no column for, such as a second web
-- shop id gained by a merge. No foreign key (entity_id names a row of
-- the entity's table): the record's delete and merge take its rows along.
CREATE TABLE external_refs (
    tenant_id     UUID        NOT NULL,
    entity        TEXT        NOT NULL CHECK (entity IN ('customer', 'supplier')),
    entity_id     UUID        NOT NULL,
    source        TEXT        NOT NULL CHECK (source ~ '^[a-z][a-z0-9_]*$'),
    connection_id TEXT        NOT NULL DEFAULT '',
    external_id   TEXT        NOT NULL CHECK (external_id <> ''),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, entity, source, connection_id, external_id)
);

CREATE INDEX external_refs_entity_idx ON external_refs (tenant_id, entity, entity_id);

ALTER TABLE external_refs ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_refs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON external_refs
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE external_refs;
DROP INDEX moneybird_import_links_target_idx;
DROP INDEX journal_lines_supplier_idx;
DROP INDEX journal_lines_customer_idx;
DROP INDEX suppliers_email_key_idx;
DROP INDEX suppliers_iban_key_idx;
DROP INDEX suppliers_kvk_key_idx;
DROP INDEX suppliers_vat_key_idx;
DROP INDEX customers_email_key_idx;
DROP INDEX customers_iban_key_idx;
DROP INDEX customers_kvk_key_idx;
DROP INDEX customers_vat_key_idx;
DROP FUNCTION party_email(TEXT);
DROP FUNCTION party_key(TEXT);
