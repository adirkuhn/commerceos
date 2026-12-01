-- +goose Up

-- A layout may print a SEPA payment QR code on invoices that can be paid
-- by bank transfer (domain/documents.EPCPayload). Off unless chosen.
ALTER TABLE document_layouts ADD COLUMN show_payment_qr BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE document_layouts DROP COLUMN show_payment_qr;
