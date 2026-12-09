-- +goose Up

-- A VAT return the shop filed outside CommerceOS, with the bookkeeping
-- app it used before: the period is filed (and locked) like any other,
-- its filed_boxes are the journal's amounts when it was marked, but the
-- shop did not file those amounts from here. Only a filed period can be.
ALTER TABLE vat_periods
    ADD COLUMN filed_elsewhere BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT vat_periods_filed_elsewhere_chk CHECK (NOT filed_elsewhere OR filed_at IS NOT NULL);

-- A filed VAT return keeps its boxes, filer and where it was filed.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION vat_period_filing_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.filed_at IS NOT NULL AND (NEW.filed_at IS DISTINCT FROM OLD.filed_at OR NEW.filed_boxes IS DISTINCT FROM OLD.filed_boxes
            OR NEW.filed_by IS DISTINCT FROM OLD.filed_by OR NEW.filed_elsewhere IS DISTINCT FROM OLD.filed_elsewhere) THEN
        RAISE EXCEPTION 'VAT_FILING_IMMUTABLE: a filed VAT return is kept as filed' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION vat_period_filing_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.filed_at IS NOT NULL AND (NEW.filed_at IS DISTINCT FROM OLD.filed_at OR NEW.filed_boxes IS DISTINCT FROM OLD.filed_boxes
            OR NEW.filed_by IS DISTINCT FROM OLD.filed_by) THEN
        RAISE EXCEPTION 'VAT_FILING_IMMUTABLE: a filed VAT return is kept as filed' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
ALTER TABLE vat_periods DROP CONSTRAINT vat_periods_filed_elsewhere_chk, DROP COLUMN filed_elsewhere;
