-- +goose Up
-- A financial year's own tax figures for the partners' deductions (NULL:
-- the ones the app knows for that year) and the assets the owners left
-- out of the KIA (a passenger car, land, a dwelling).
CREATE TABLE income_tax_years (
    tenant_id         UUID   NOT NULL,
    financial_year_id UUID   PRIMARY KEY REFERENCES financial_years(id) ON DELETE CASCADE,
    params            JSONB,
    kia_excluded      UUID[] NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_income_tax_years_tenant ON income_tax_years (tenant_id);

ALTER TABLE income_tax_years ENABLE ROW LEVEL SECURITY;
ALTER TABLE income_tax_years FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON income_tax_years
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- What a partner says about their year: the hours criterion met, a
-- starter. No row: neither.
CREATE TABLE income_tax_partner_years (
    tenant_id         UUID    NOT NULL,
    financial_year_id UUID    NOT NULL REFERENCES financial_years(id) ON DELETE CASCADE,
    partner_id        UUID    NOT NULL REFERENCES partners(id) ON DELETE RESTRICT,
    meets_hours       BOOLEAN NOT NULL,
    starter           BOOLEAN NOT NULL,
    PRIMARY KEY (financial_year_id, partner_id)
);
CREATE INDEX idx_income_tax_partner_years_partner ON income_tax_partner_years (tenant_id, partner_id);

ALTER TABLE income_tax_partner_years ENABLE ROW LEVEL SECURITY;
ALTER TABLE income_tax_partner_years FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON income_tax_partner_years
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE income_tax_partner_years;
DROP TABLE income_tax_years;
