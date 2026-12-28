-- +goose Up

-- Who owns the business (domain/owners). The legal form decides whether
-- the year's result is the owners' own: a VOF's partners or a sole
-- trader (eenmanszaak) get it split at the year end; a BV keeps it.
ALTER TABLE bookkeeping_settings ADD COLUMN legal_form TEXT NOT NULL DEFAULT ''
    CHECK (legal_form IN ('', 'vof', 'eenmanszaak', 'bv'));

-- A partner, number 1 to 5 (the RGS equity heading: BEivKap, BEivKa2 to
-- BEivKa5), with their capital and private deposit and withdrawal
-- accounts.
CREATE TABLE partners (
    id                     UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id              UUID        NOT NULL,
    number                 SMALLINT    NOT NULL CHECK (number BETWEEN 1 AND 5),
    name                   TEXT        NOT NULL CHECK (name <> ''),
    joined_on              DATE,
    left_on                DATE,
    capital_account_id     UUID        NOT NULL REFERENCES ledger_accounts(id) ON DELETE RESTRICT,
    deposits_account_id    UUID        NOT NULL REFERENCES ledger_accounts(id) ON DELETE RESTRICT,
    withdrawals_account_id UUID        NOT NULL REFERENCES ledger_accounts(id) ON DELETE RESTRICT,
    archived_at            TIMESTAMPTZ,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (left_on IS NULL OR joined_on IS NULL OR left_on >= joined_on),
    UNIQUE (tenant_id, number)
);

ALTER TABLE partners ENABLE ROW LEVEL SECURITY;
ALTER TABLE partners FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON partners
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- A financial year's profit split: per partner a labour fee, interest on
-- their capital at the year's start, and a share of the rest. A year laid
-- out again (another start month) loses its split with it.
CREATE TABLE profit_split_shares (
    tenant_id             UUID    NOT NULL,
    financial_year_id     UUID    NOT NULL REFERENCES financial_years(id) ON DELETE CASCADE,
    partner_id            UUID    NOT NULL REFERENCES partners(id) ON DELETE RESTRICT,
    position              INT     NOT NULL,
    labour_fee_minor      BIGINT  NOT NULL DEFAULT 0 CHECK (labour_fee_minor >= 0),
    interest_basis_points INT     NOT NULL DEFAULT 0 CHECK (interest_basis_points >= 0),
    share_basis_points    INT     NOT NULL CHECK (share_basis_points BETWEEN 0 AND 10000),
    PRIMARY KEY (financial_year_id, partner_id)
);
CREATE INDEX idx_profit_split_shares_partner ON profit_split_shares (tenant_id, partner_id);

ALTER TABLE profit_split_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE profit_split_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON profit_split_shares
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE profit_split_shares;
DROP TABLE partners;
ALTER TABLE bookkeeping_settings DROP COLUMN legal_form;
