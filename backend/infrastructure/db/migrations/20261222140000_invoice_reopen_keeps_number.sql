-- +goose Up

-- An issued invoice nobody has seen yet can be reopened (#281): it goes
-- back to a draft that keeps its number, so issuing it again reuses that
-- number and the series has no gap. A draft may now be numbered; an issued
-- invoice still must be. The old check (a draft has no number, an issued
-- invoice has one) was unnamed, so it is found by what it says.
-- +goose StatementBegin
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint
    WHERE conrelid = 'invoices'::regclass AND contype = 'c'
      AND pg_get_constraintdef(oid) = 'CHECK (((status = ''draft''::text) = (number = ''''::text)))';
    IF c IS NULL THEN
        RAISE EXCEPTION 'invoices: the check that a draft has no number is not found';
    END IF;
    EXECUTE format('ALTER TABLE invoices DROP CONSTRAINT %I', c);
END $$;
-- +goose StatementEnd

-- Every row already meets it (it is weaker than the old check), so it is
-- added without a scan under the table lock and validated after.
ALTER TABLE invoices ADD CONSTRAINT invoices_issued_numbered CHECK (status = 'draft' OR number <> '') NOT VALID;
ALTER TABLE invoices VALIDATE CONSTRAINT invoices_issued_numbered;

-- +goose Down
ALTER TABLE invoices DROP CONSTRAINT invoices_issued_numbered;
ALTER TABLE invoices ADD CONSTRAINT invoices_check CHECK ((status = 'draft') = (number = ''));
