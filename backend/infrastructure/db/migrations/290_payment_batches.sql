-- +goose Up

-- Supplier payment batches (domain/banking): booked incoming documents
-- paid from one bank account in one SEPA (pain.001) file.
--
-- A batch's status is not stored: it is a draft until its file is first
-- downloaded (exported_at), and done once every item is paid by bank
-- payments that point at it (incoming_document_payments.payment_batch_item_id).
--
-- An item keeps the supplier's name, IBAN and BIC as they were when the
-- batch was made: they are what the file sent, even if the supplier's
-- details change afterwards.

ALTER TABLE incoming_documents ADD CONSTRAINT incoming_documents_tenant_id_key UNIQUE (tenant_id, id);

CREATE TABLE payment_batches (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID        NOT NULL,
    account_id     UUID        NOT NULL,
    execution_date DATE        NOT NULL,
    exported_at    TIMESTAMPTZ,
    created_by     UUID,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX payment_batches_tenant_idx ON payment_batches (tenant_id, execution_date DESC);

CREATE TABLE payment_batch_items (
    id                 UUID   PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID   NOT NULL,
    batch_id           UUID   NOT NULL,
    document_id        UUID   NOT NULL,
    position           INTEGER NOT NULL DEFAULT 0,
    amount_minor       BIGINT NOT NULL CHECK (amount_minor > 0),
    creditor_name      TEXT   NOT NULL CHECK (btrim(creditor_name) <> ''),
    creditor_iban      TEXT   NOT NULL CHECK (creditor_iban <> ''),
    creditor_bic       TEXT   NOT NULL DEFAULT '',
    remittance         TEXT   NOT NULL DEFAULT '',
    creditor_reference TEXT   NOT NULL DEFAULT '',
    UNIQUE (tenant_id, id),
    UNIQUE (batch_id, document_id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES payment_batches (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, document_id) REFERENCES incoming_documents (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX payment_batch_items_document_idx ON payment_batch_items (tenant_id, document_id);

-- A bank payment of a document can say which batch item it pays. A batch
-- whose items are paid cannot be deleted (RESTRICT); unlinking the payment
-- deletes it first.
ALTER TABLE incoming_document_payments
    ADD COLUMN payment_batch_item_id UUID,
    ADD CONSTRAINT incoming_document_payments_batch_item_chk CHECK (payment_batch_item_id IS NULL OR bank_transaction_id IS NOT NULL),
    ADD CONSTRAINT incoming_document_payments_batch_item_fk FOREIGN KEY (tenant_id, payment_batch_item_id)
        REFERENCES payment_batch_items (tenant_id, id) ON DELETE RESTRICT;
CREATE INDEX incoming_document_payments_batch_item_idx ON incoming_document_payments (payment_batch_item_id)
    WHERE payment_batch_item_id IS NOT NULL;

ALTER TABLE payment_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_batches FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON payment_batches
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE payment_batch_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_batch_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON payment_batch_items
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
ALTER TABLE incoming_document_payments DROP COLUMN payment_batch_item_id;
DROP TABLE payment_batch_items;
DROP TABLE payment_batches;
ALTER TABLE incoming_documents DROP CONSTRAINT incoming_documents_tenant_id_key;
