-- +goose Up

-- What a layout prints (domain/layouts): the logo's size (and centred), the
-- text size, the shop's details and document facts it leaves out, and
-- whether an invoice ends with how to pay. Hidden rather than shown, so
-- an empty set prints everything.
ALTER TABLE document_layouts DROP CONSTRAINT document_layouts_logo_side_check;
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_logo_side_check CHECK (logo_side IN ('left', 'center', 'right'));
ALTER TABLE document_layouts
    ADD COLUMN logo_size TEXT NOT NULL DEFAULT 'medium' CHECK (logo_size IN ('small', 'medium', 'large')),
    ADD COLUMN text_size TEXT NOT NULL DEFAULT 'normal' CHECK (text_size IN ('small', 'normal', 'large')),
    ADD COLUMN hidden_details TEXT[] NOT NULL DEFAULT '{}'
        CHECK (hidden_details <@ ARRAY['coc', 'vat', 'iban', 'bic', 'email', 'phone', 'website']),
    ADD COLUMN hidden_facts TEXT[] NOT NULL DEFAULT '{}'
        CHECK (hidden_facts <@ ARRAY['due_date', 'valid_until', 'credits', 'reference']),
    ADD COLUMN hide_payment_text BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE document_layouts
    DROP COLUMN hide_payment_text,
    DROP COLUMN hidden_facts,
    DROP COLUMN hidden_details,
    DROP COLUMN text_size,
    DROP COLUMN logo_size;
UPDATE document_layouts SET logo_side = 'left' WHERE logo_side = 'center';
ALTER TABLE document_layouts DROP CONSTRAINT document_layouts_logo_side_check;
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_logo_side_check CHECK (logo_side IN ('left', 'right'));
