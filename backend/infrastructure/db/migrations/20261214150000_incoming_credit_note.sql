-- +goose Up

-- A supplier's credit note (domain/incoming CreditNote): typed in as
-- printed, positive, and booked the other way round. Like a purchase
-- invoice it names its supplier and the supplier's number once booked.
-- corrects_reference is the number of the invoice it corrects, as
-- printed; kept on a credit note only.
ALTER TABLE incoming_documents DROP CONSTRAINT incoming_documents_kind_check;
ALTER TABLE incoming_documents ADD CONSTRAINT incoming_documents_kind_check
    CHECK (kind IN ('purchase_invoice', 'receipt', 'credit_note', 'general'));

-- +goose StatementBegin
DO $$
DECLARE c TEXT;
BEGIN
    SELECT conname INTO c FROM pg_constraint
    WHERE conrelid = 'incoming_documents'::regclass AND contype = 'c'
      AND pg_get_constraintdef(oid) LIKE '%supplier_id IS NOT NULL%';
    EXECUTE format('ALTER TABLE incoming_documents DROP CONSTRAINT %I', c);
END $$;
-- +goose StatementEnd
ALTER TABLE incoming_documents ADD CONSTRAINT incoming_documents_booked_supplier_check
    CHECK (status = 'draft' OR kind NOT IN ('purchase_invoice', 'credit_note') OR (supplier_id IS NOT NULL AND reference <> ''));

ALTER TABLE incoming_documents
    ADD COLUMN corrects_reference TEXT NOT NULL DEFAULT ''
        CONSTRAINT incoming_documents_corrects_reference_check
        CHECK (char_length(corrects_reference) <= 100 AND (kind = 'credit_note' OR corrects_reference = ''));

-- +goose Down

ALTER TABLE incoming_documents DROP COLUMN corrects_reference;
ALTER TABLE incoming_documents DROP CONSTRAINT incoming_documents_booked_supplier_check;
ALTER TABLE incoming_documents ADD CONSTRAINT incoming_documents_booked_supplier_check
    CHECK (status = 'draft' OR kind <> 'purchase_invoice' OR (supplier_id IS NOT NULL AND reference <> ''));
ALTER TABLE incoming_documents DROP CONSTRAINT incoming_documents_kind_check;
ALTER TABLE incoming_documents ADD CONSTRAINT incoming_documents_kind_check
    CHECK (kind IN ('purchase_invoice', 'receipt', 'general'));
