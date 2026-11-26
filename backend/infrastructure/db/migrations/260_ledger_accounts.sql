-- +goose Up

-- A shop's chart of accounts (domain/ledger): set up once, from a chart
-- scheme or empty, when Financial is turned on.
CREATE TABLE ledger_accounts (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    code       TEXT        NOT NULL CHECK (btrim(code) <> ''),
    name       TEXT        NOT NULL CHECK (btrim(name) <> ''),
    type       TEXT        NOT NULL CHECK (type IN ('fixed_assets', 'current_assets', 'liquid_assets', 'equity', 'provisions',
                   'long_term_liabilities', 'current_liabilities', 'revenue', 'cost_of_sales', 'expenses', 'financial', 'taxes')),
    taxonomy   TEXT        NOT NULL DEFAULT '',
    role       TEXT        NOT NULL DEFAULT '',
    position   INTEGER     NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX ledger_accounts_tenant_code_idx ON ledger_accounts (tenant_id, code);
-- One account per role per shop.
CREATE UNIQUE INDEX ledger_accounts_tenant_role_idx ON ledger_accounts (tenant_id, role) WHERE role <> '';

ALTER TABLE ledger_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ledger_accounts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- How a shop's chart was started; no row means not set up yet.
CREATE TABLE chart_setups (
    tenant_id UUID        PRIMARY KEY,
    scheme    TEXT        NOT NULL DEFAULT '',
    set_up_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chart_setups ENABLE ROW LEVEL SECURITY;
ALTER TABLE chart_setups FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON chart_setups
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE chart_setups;
DROP TABLE ledger_accounts;
