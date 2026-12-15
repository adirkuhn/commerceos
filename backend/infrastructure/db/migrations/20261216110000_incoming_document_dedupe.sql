-- +goose Up

-- An incoming document can reach the shop from more than one source: an
-- upload, a mail, a purchase order's receiving, a bookkeeping import.
-- Before a source stores one it looks for the same document already here
-- (domain/incoming dedupe): by its files' sha256 (indexed since 285) and
-- by supplier (incoming_documents_supplier_idx). The id a source gave a
-- document that has no column of its own for it (a second mail with the
-- same file, the mail of a document merged away) goes into external_refs.
ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier', 'incoming_document'));

-- Merging a document away moves its supplier memories and the readings
-- that learnt from it; both are found by document.
CREATE INDEX supplier_memories_document_idx ON supplier_memories (document_id) WHERE document_id IS NOT NULL;
CREATE INDEX incoming_recognitions_memory_document_idx ON incoming_recognitions (memory_document_id) WHERE memory_document_id IS NOT NULL;

-- +goose Down
DROP INDEX incoming_recognitions_memory_document_idx;
DROP INDEX supplier_memories_document_idx;
DELETE FROM external_refs WHERE entity = 'incoming_document';
ALTER TABLE external_refs DROP CONSTRAINT external_refs_entity_check;
ALTER TABLE external_refs ADD CONSTRAINT external_refs_entity_check
    CHECK (entity IN ('customer', 'supplier'));
