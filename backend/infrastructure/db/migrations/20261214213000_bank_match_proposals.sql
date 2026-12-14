-- +goose Up

-- Proposed matches (domain/banking): the one open sales invoice or
-- incoming document an unmatched bank transaction clearly pays, for the
-- shop to confirm or reject. A proposal books nothing: confirming it makes
-- the payment as a match by hand, and the proposal goes. A rejected one is
-- kept (rejected_at) so the same proposal is not made again. reasons are
-- why it was proposed, as they were when it was made.
CREATE TABLE bank_match_proposals (
    id                   UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id            UUID        NOT NULL,
    transaction_id       UUID        NOT NULL,
    invoice_id           UUID,
    incoming_document_id UUID,
    reasons              TEXT[]      NOT NULL DEFAULT '{}'
        CHECK (reasons <@ ARRAY['rf', 'number', 'amount', 'iban', 'name', 'date', 'batch']::text[]),
    rejected_at          TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((invoice_id IS NULL) <> (incoming_document_id IS NULL)),
    FOREIGN KEY (tenant_id, transaction_id) REFERENCES bank_transactions (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, incoming_document_id) REFERENCES incoming_documents (tenant_id, id) ON DELETE CASCADE
);

-- One open proposal per transaction; one proposal (open or rejected) per
-- transaction and document.
CREATE UNIQUE INDEX bank_match_proposals_open_idx ON bank_match_proposals (transaction_id) WHERE rejected_at IS NULL;
CREATE UNIQUE INDEX bank_match_proposals_invoice_idx ON bank_match_proposals (invoice_id, transaction_id) WHERE invoice_id IS NOT NULL;
CREATE UNIQUE INDEX bank_match_proposals_incoming_idx ON bank_match_proposals (incoming_document_id, transaction_id) WHERE incoming_document_id IS NOT NULL;
CREATE INDEX bank_match_proposals_tenant_idx ON bank_match_proposals (tenant_id);

ALTER TABLE bank_match_proposals ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_match_proposals FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_match_proposals
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE bank_match_proposals;
