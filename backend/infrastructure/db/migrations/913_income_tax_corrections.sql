-- +goose Up
-- A partner's fiscal corrections (fiscale correcties) on their share of a
-- financial year's profit, for their income-tax return: what the tax
-- counts differently from the books. Kept per year and partner, replaced
-- as a whole. A year laid out again loses them with it.
CREATE TABLE income_tax_corrections (
    tenant_id         UUID         NOT NULL,
    financial_year_id UUID         NOT NULL REFERENCES financial_years(id) ON DELETE CASCADE,
    partner_id        UUID         NOT NULL REFERENCES partners(id) ON DELETE RESTRICT,
    position          INT          NOT NULL,
    description       VARCHAR(200) NOT NULL CHECK (btrim(description) <> ''),
    amount_minor      BIGINT       NOT NULL CHECK (amount_minor <> 0),
    PRIMARY KEY (financial_year_id, partner_id, position)
);
CREATE INDEX idx_income_tax_corrections_partner ON income_tax_corrections (tenant_id, partner_id);

ALTER TABLE income_tax_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE income_tax_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON income_tax_corrections
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE income_tax_corrections;
