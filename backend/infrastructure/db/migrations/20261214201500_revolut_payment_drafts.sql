-- +goose Up

-- Supplier payments through a Revolut payment draft (domain/banking): a
-- batch is either a SEPA file the shop uploads, or a payment draft
-- CommerceOS puts in Revolut Business, which the shop approves and sends
-- there. exported_at is when the file was first downloaded or when Revolut
-- made the draft; revolut_draft_id is Revolut's id for it. A Revolut batch
-- without a draft id is one Revolut did not answer for; sending it again
-- finds the draft by its title first.
ALTER TABLE payment_batches
    ADD COLUMN method TEXT NOT NULL DEFAULT 'sepa_file' CHECK (method IN ('sepa_file', 'revolut_draft')),
    ADD COLUMN revolut_draft_id TEXT NOT NULL DEFAULT '' CHECK (char_length(revolut_draft_id) <= 100),
    ADD CONSTRAINT payment_batches_revolut_draft_chk
        CHECK (revolut_draft_id = '' OR (method = 'revolut_draft' AND exported_at IS NOT NULL));

-- Whether the shop offers Revolut drafts, and the account (read through a
-- Revolut connection) a draft pays from unless another is chosen.
ALTER TABLE bank_connection_settings
    ADD COLUMN revolut_drafts BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN revolut_drafts_account_id UUID,
    ADD CONSTRAINT bank_connection_settings_revolut_account_fk FOREIGN KEY (tenant_id, revolut_drafts_account_id)
        REFERENCES financial_accounts (tenant_id, id) ON DELETE SET NULL (revolut_drafts_account_id);

-- +goose Down
ALTER TABLE bank_connection_settings
    DROP CONSTRAINT bank_connection_settings_revolut_account_fk,
    DROP COLUMN revolut_drafts_account_id,
    DROP COLUMN revolut_drafts;
UPDATE incoming_document_payments SET payment_batch_item_id = NULL
    WHERE payment_batch_item_id IN (SELECT i.id FROM payment_batch_items i JOIN payment_batches b ON b.id = i.batch_id WHERE b.method = 'revolut_draft');
DELETE FROM payment_batches WHERE method = 'revolut_draft';
ALTER TABLE payment_batches
    DROP CONSTRAINT payment_batches_revolut_draft_chk,
    DROP COLUMN revolut_draft_id,
    DROP COLUMN method;
