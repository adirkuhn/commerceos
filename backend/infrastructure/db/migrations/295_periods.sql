-- +goose Up

-- A shop's financial years (domain/periods), laid out as calendar years
-- from the books' first day. A year is closed once its result is moved to
-- the result account by a closing entry; closed_by is the user who closed
-- it.
CREATE TABLE financial_years (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    start_date DATE        NOT NULL,
    end_date   DATE        NOT NULL,
    closed_at  TIMESTAMPTZ,
    closed_by  UUID,
    CHECK (end_date >= start_date),
    CHECK (closed_at IS NOT NULL OR closed_by IS NULL),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, start_date)
);

-- A shop's VAT periods, one per VAT return. The frequency is stored: a
-- first period that starts late (1 November to 31 December) could be a
-- quarter's or a year's. filed_at is set when the return is filed
-- (stage 6d).
CREATE TABLE vat_periods (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    start_date DATE        NOT NULL,
    end_date   DATE        NOT NULL,
    frequency  TEXT        NOT NULL CHECK (frequency IN ('month', 'quarter', 'year')),
    filed_at   TIMESTAMPTZ,
    CHECK (end_date >= start_date),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, start_date)
);

-- How often the shop files its VAT return; no row is quarterly.
CREATE TABLE bookkeeping_settings (
    tenant_id     UUID PRIMARY KEY,
    vat_frequency TEXT NOT NULL DEFAULT 'quarter' CHECK (vat_frequency IN ('month', 'quarter', 'year'))
);

ALTER TABLE financial_years ENABLE ROW LEVEL SECURITY;
ALTER TABLE financial_years FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON financial_years
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE vat_periods ENABLE ROW LEVEL SECURITY;
ALTER TABLE vat_periods FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON vat_periods
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bookkeeping_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE bookkeeping_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bookkeeping_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Years (and VAT periods) of a shop never overlap. A closed year (a filed
-- VAT period) keeps its days and is not deleted; only reopening (6d:
-- correcting a filing) changes its closed_at (filed_at).
-- +goose StatementBegin
CREATE FUNCTION period_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER financial_years_guard BEFORE INSERT OR UPDATE OR DELETE ON financial_years
    FOR EACH ROW EXECUTE FUNCTION period_guard();
CREATE TRIGGER vat_periods_guard BEFORE INSERT OR UPDATE OR DELETE ON vat_periods
    FOR EACH ROW EXECUTE FUNCTION period_guard();

-- The last locked day of a shop's books: the end of its last closed year
-- or of its last filed VAT period, whichever is later. A year's closing
-- entry books no VAT, so for it (and its reversal) only closed years
-- count.
-- +goose StatementBegin
CREATE FUNCTION journal_lock_date(tenant UUID, closing BOOLEAN) RETURNS DATE LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN closing THEN y.d ELSE GREATEST(y.d, v.d) END
    FROM (SELECT max(end_date) AS d FROM financial_years WHERE tenant_id = tenant AND closed_at IS NOT NULL) y,
         (SELECT max(end_date) AS d FROM vat_periods WHERE tenant_id = tenant AND filed_at IS NOT NULL) v
$$;
-- +goose StatementEnd

-- Nothing is posted on or before the lock date.
-- +goose StatementBegin
CREATE FUNCTION journal_entry_period_open() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER journal_entries_period_open BEFORE INSERT ON journal_entries
    FOR EACH ROW EXECUTE FUNCTION journal_entry_period_open();

-- A year's closing entry, posted on its last day.
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_kind_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_kind_check
    CHECK (kind IN ('manual', 'opening', 'auto', 'reversal', 'closing'));

-- +goose Down
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_kind_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_kind_check
    CHECK (kind IN ('manual', 'opening', 'auto', 'reversal'));
DROP TRIGGER journal_entries_period_open ON journal_entries;
DROP FUNCTION journal_entry_period_open();
DROP FUNCTION journal_lock_date(UUID, BOOLEAN);
DROP TABLE bookkeeping_settings;
DROP TABLE vat_periods;
DROP TABLE financial_years;
DROP FUNCTION period_guard();
