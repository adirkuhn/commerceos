-- +goose Up

-- The day a shop's books start (the first of a month), when it picked
-- one: documents dated before it stay as records and are not posted, and
-- its years and VAT periods are laid out from it.
ALTER TABLE bookkeeping_settings
    ADD COLUMN books_from DATE CHECK (extract(day FROM books_from) = 1);

-- Nothing is posted before the books start either. Entries are posted
-- under a shared lock that moving the start (BooksStartRepo.LockPosting) holds
-- alone: a document posted while it moves is checked against the new day.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_entry_period_open() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    closing BOOLEAN;
    lock    DATE;
    first   DATE;
BEGIN
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('books-start:' || NEW.tenant_id::text, 0));
    SELECT books_from INTO first FROM bookkeeping_settings WHERE tenant_id = NEW.tenant_id;
    IF first IS NOT NULL AND NEW.entry_date < first THEN
        RAISE EXCEPTION 'BEFORE_BOOKS_START: % is before %, the day the books start', NEW.entry_date, first
            USING ERRCODE = 'check_violation';
    END IF;
    closing := NEW.kind = 'closing' OR (NEW.kind = 'reversal' AND EXISTS (
        SELECT 1 FROM journal_entries r WHERE r.id = NEW.reverses_entry_id AND r.kind = 'closing'));
    lock := journal_lock_date(NEW.tenant_id, closing);
    IF lock IS NOT NULL AND NEW.entry_date <= lock THEN
        RAISE EXCEPTION 'PERIOD_LOCKED: % is on or before the lock date %', NEW.entry_date, lock
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Starting the books later removes the VAT periods before that day,
-- including those only marked as filed elsewhere: their delete goes
-- through in a transaction that set app.journal_reset to the row's own
-- shop (331). One filed here is always kept.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION period_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    locked BOOLEAN;
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        IF TG_TABLE_NAME = 'financial_years' THEN
            locked := OLD.closed_at IS NOT NULL;
        ELSE
            locked := OLD.filed_at IS NOT NULL;
            IF TG_OP = 'DELETE' AND OLD.filed_elsewhere AND current_setting('app.journal_reset', true) = OLD.tenant_id::text THEN
                locked := FALSE;
            END IF;
        END IF;
        IF locked AND (TG_OP = 'DELETE' OR NEW.start_date <> OLD.start_date OR NEW.end_date <> OLD.end_date) THEN
            RAISE EXCEPTION 'PERIOD_LOCKED: a closed year or filed VAT period keeps its days'
                USING ERRCODE = 'restrict_violation';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
    END IF;
    IF TG_TABLE_NAME = 'financial_years' THEN
        PERFORM 1 FROM financial_years
            WHERE tenant_id = NEW.tenant_id AND id <> NEW.id AND start_date <= NEW.end_date AND end_date >= NEW.start_date;
    ELSE
        PERFORM 1 FROM vat_periods
            WHERE tenant_id = NEW.tenant_id AND id <> NEW.id AND start_date <= NEW.end_date AND end_date >= NEW.start_date;
    END IF;
    IF FOUND THEN
        RAISE EXCEPTION 'PERIOD_OVERLAP: % % to % overlaps another', TG_TABLE_NAME, NEW.start_date, NEW.end_date
            USING ERRCODE = 'exclusion_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION period_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    locked BOOLEAN;
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        IF TG_TABLE_NAME = 'financial_years' THEN
            locked := OLD.closed_at IS NOT NULL;
        ELSE
            locked := OLD.filed_at IS NOT NULL;
        END IF;
        IF locked AND (TG_OP = 'DELETE' OR NEW.start_date <> OLD.start_date OR NEW.end_date <> OLD.end_date) THEN
            RAISE EXCEPTION 'PERIOD_LOCKED: a closed year or filed VAT period keeps its days'
                USING ERRCODE = 'restrict_violation';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
    END IF;
    IF TG_TABLE_NAME = 'financial_years' THEN
        PERFORM 1 FROM financial_years
            WHERE tenant_id = NEW.tenant_id AND id <> NEW.id AND start_date <= NEW.end_date AND end_date >= NEW.start_date;
    ELSE
        PERFORM 1 FROM vat_periods
            WHERE tenant_id = NEW.tenant_id AND id <> NEW.id AND start_date <= NEW.end_date AND end_date >= NEW.start_date;
    END IF;
    IF FOUND THEN
        RAISE EXCEPTION 'PERIOD_OVERLAP: % % to % overlaps another', TG_TABLE_NAME, NEW.start_date, NEW.end_date
            USING ERRCODE = 'exclusion_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_entry_period_open() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    closing BOOLEAN;
    lock    DATE;
BEGIN
    closing := NEW.kind = 'closing' OR (NEW.kind = 'reversal' AND EXISTS (
        SELECT 1 FROM journal_entries r WHERE r.id = NEW.reverses_entry_id AND r.kind = 'closing'));
    lock := journal_lock_date(NEW.tenant_id, closing);
    IF lock IS NOT NULL AND NEW.entry_date <= lock THEN
        RAISE EXCEPTION 'PERIOD_LOCKED: % is on or before the lock date %', NEW.entry_date, lock
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
ALTER TABLE bookkeeping_settings DROP COLUMN books_from;
