-- +goose Up

-- An OSS code charges a consumer in another EU country that country's VAT
-- (one-stop shop): country names it. The shop's own codes have none.
ALTER TABLE vat_codes ADD COLUMN country CHAR(2) CHECK (country ~ '^[A-Z]{2}$');

-- Whether the shop is registered for the one-stop shop: its sales to
-- consumers in other EU countries then charge their country's VAT, also
-- below the EUR 10,000 threshold.
ALTER TABLE bookkeeping_settings ADD COLUMN oss_registered BOOLEAN NOT NULL DEFAULT FALSE;

-- A filed VAT return: who filed it and its boxes in whole euros as filed.
-- The boxes are kept as evidence of what was declared; recomputing them
-- from the journal later may differ, and that difference is a correction.
ALTER TABLE vat_periods
    ADD COLUMN filed_by    UUID,
    ADD COLUMN filed_boxes JSONB,
    ADD CONSTRAINT vat_periods_filed_chk CHECK ((filed_at IS NULL) = (filed_boxes IS NULL) AND (filed_at IS NOT NULL OR filed_by IS NULL));

-- A filed correction (suppletie) of a filed VAT period: the boxes it
-- declared, and the entries it took. Those entries are dated in a later,
-- open period and change the filed one; once corrected they are left out
-- of the return of the period they are dated in.
CREATE TABLE vat_corrections (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID        NOT NULL,
    vat_period_id UUID        NOT NULL,
    filed_at      TIMESTAMPTZ NOT NULL,
    filed_by      UUID,
    boxes         JSONB       NOT NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, vat_period_id) REFERENCES vat_periods (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX vat_corrections_period_idx ON vat_corrections (tenant_id, vat_period_id);

CREATE TABLE vat_correction_entries (
    tenant_id         UUID NOT NULL,
    vat_correction_id UUID NOT NULL,
    journal_entry_id  UUID NOT NULL,
    PRIMARY KEY (vat_correction_id, journal_entry_id),
    -- An entry corrects one filed period once.
    UNIQUE (tenant_id, journal_entry_id),
    FOREIGN KEY (tenant_id, vat_correction_id) REFERENCES vat_corrections (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, journal_entry_id) REFERENCES journal_entries (tenant_id, id) ON DELETE RESTRICT
);

-- A filed quarterly OSS return: per country and rate, the turnover and
-- VAT declared (euros and cents), kept as filed.
CREATE TABLE oss_returns (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    start_date DATE        NOT NULL CHECK (extract(day FROM start_date) = 1 AND extract(month FROM start_date) IN (1, 4, 7, 10)),
    filed_at   TIMESTAMPTZ NOT NULL,
    filed_by   UUID,
    lines      JSONB       NOT NULL,
    UNIQUE (tenant_id, start_date)
);

ALTER TABLE vat_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE vat_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON vat_corrections
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE vat_correction_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE vat_correction_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON vat_correction_entries
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE oss_returns ENABLE ROW LEVEL SECURITY;
ALTER TABLE oss_returns FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON oss_returns
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Filings are evidence: they are never changed or deleted.
-- +goose StatementBegin
CREATE FUNCTION vat_filing_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'VAT_FILING_IMMUTABLE: % rows are kept as filed', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vat_corrections_immutable BEFORE UPDATE OR DELETE ON vat_corrections
    FOR EACH ROW EXECUTE FUNCTION vat_filing_immutable();
CREATE TRIGGER vat_correction_entries_immutable BEFORE UPDATE OR DELETE ON vat_correction_entries
    FOR EACH ROW EXECUTE FUNCTION vat_filing_immutable();
CREATE TRIGGER oss_returns_immutable BEFORE UPDATE OR DELETE ON oss_returns
    FOR EACH ROW EXECUTE FUNCTION vat_filing_immutable();

-- A filed VAT return keeps its boxes and filer; it is not unfiled.
-- +goose StatementBegin
CREATE FUNCTION vat_period_filing_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.filed_at IS NOT NULL AND (NEW.filed_at IS DISTINCT FROM OLD.filed_at OR NEW.filed_boxes IS DISTINCT FROM OLD.filed_boxes
            OR NEW.filed_by IS DISTINCT FROM OLD.filed_by) THEN
        RAISE EXCEPTION 'VAT_FILING_IMMUTABLE: a filed VAT return is kept as filed' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vat_periods_filing_kept BEFORE UPDATE ON vat_periods
    FOR EACH ROW EXECUTE FUNCTION vat_period_filing_kept();

-- +goose Down
DROP TRIGGER vat_periods_filing_kept ON vat_periods;
DROP FUNCTION vat_period_filing_kept();
DROP TABLE oss_returns;
DROP TABLE vat_correction_entries;
DROP TABLE vat_corrections;
DROP FUNCTION vat_filing_immutable();
ALTER TABLE vat_periods DROP CONSTRAINT vat_periods_filed_chk, DROP COLUMN filed_boxes, DROP COLUMN filed_by;
ALTER TABLE bookkeeping_settings DROP COLUMN oss_registered;
ALTER TABLE vat_codes DROP COLUMN country;
