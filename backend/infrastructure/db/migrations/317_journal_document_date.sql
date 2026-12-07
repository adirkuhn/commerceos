-- +goose Up
-- An automatic entry booked on the first open day because its document's
-- date was locked (a filed VAT period, a closed year) keeps that date:
-- the period the entry belongs to. A late document in a filed VAT period
-- then shows as a correction of that period instead of changing its
-- return. NULL for every other entry. It is a fact of the entry when it
-- was posted -- the document may change later -- so it is not derivable.
ALTER TABLE journal_entries ADD COLUMN document_date DATE;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_document_date_chk
    CHECK (document_date IS NULL OR (kind = 'auto' AND document_date < entry_date));

-- +goose Down
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_document_date_chk;
ALTER TABLE journal_entries DROP COLUMN document_date;
