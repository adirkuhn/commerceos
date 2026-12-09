-- +goose Up

-- Financial accounts (domain/banking): where a shop's money is -- a bank
-- account, the cash till, a card, or a payment provider's balance. Each
-- is booked on its own liquid-assets ledger account once the shop's chart
-- is set up (ledger_account_id stays empty until then). The balance is the
-- opening balance plus the transactions, worked out, never stored.
CREATE TABLE financial_accounts (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             UUID        NOT NULL,
    name                  TEXT        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    kind                  TEXT        NOT NULL CHECK (kind IN ('bank', 'cash', 'card', 'payment_provider')),
    provider              TEXT        NOT NULL DEFAULT '' CHECK (provider IN ('', 'stripe', 'revolut', 'woo', 'other')),
    iban                  TEXT        NOT NULL DEFAULT '',
    currency              TEXT        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    active                BOOLEAN     NOT NULL DEFAULT TRUE,
    opening_balance_minor BIGINT      NOT NULL DEFAULT 0,
    opening_date          DATE,
    ledger_account_id     UUID,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    CHECK ((kind = 'payment_provider') = (provider <> '')),
    CHECK (kind = 'bank' OR iban = ''),
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT
);

-- An IBAN is one account of the shop; so is a ledger account.
CREATE UNIQUE INDEX financial_accounts_iban_idx ON financial_accounts (tenant_id, iban) WHERE iban <> '';
CREATE UNIQUE INDEX financial_accounts_ledger_idx ON financial_accounts (tenant_id, ledger_account_id) WHERE ledger_account_id IS NOT NULL;

-- A financial account is booked on a liquid-assets account.
-- +goose StatementBegin
CREATE FUNCTION financial_account_ledger_is_liquid() RETURNS trigger AS $$
BEGIN
    IF NEW.ledger_account_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM ledger_accounts a
        WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.ledger_account_id AND a.type = 'liquid_assets') THEN
        RAISE EXCEPTION 'BANK_LEDGER_NOT_LIQUID' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER financial_accounts_ledger BEFORE INSERT OR UPDATE OF ledger_account_id ON financial_accounts
    FOR EACH ROW EXECUTE FUNCTION financial_account_ledger_is_liquid();

-- One reading of a statement file into one account. The counts say what
-- the file held: rows added and rows already there (skipped).
CREATE TABLE bank_imports (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    account_id  UUID        NOT NULL,
    format      TEXT        NOT NULL CHECK (format IN ('camt', 'mt940', 'revolut', 'csv')),
    file_name   TEXT        NOT NULL DEFAULT '',
    added       INTEGER     NOT NULL CHECK (added >= 0),
    skipped     INTEGER     NOT NULL CHECK (skipped >= 0),
    created_by  UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX bank_imports_account_idx ON bank_imports (tenant_id, account_id, created_at DESC);

-- A transaction on an account; a positive amount came in. dedupe_key
-- finds a row a statement already brought in (empty for one typed in by
-- hand). processed marks a transaction dealt with.
CREATE TABLE bank_transactions (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    account_id        UUID        NOT NULL,
    booking_date      DATE        NOT NULL,
    value_date        DATE,
    amount_minor      BIGINT      NOT NULL CHECK (amount_minor <> 0),
    counterparty_name TEXT        NOT NULL DEFAULT '',
    counterparty_iban TEXT        NOT NULL DEFAULT '',
    description       TEXT        NOT NULL DEFAULT '',
    bank_reference    TEXT        NOT NULL DEFAULT '',
    source            TEXT        NOT NULL CHECK (source IN ('file', 'manual', 'api')),
    import_id         UUID,
    dedupe_key        TEXT        NOT NULL DEFAULT '',
    processed         BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((source = 'manual') = (dedupe_key = '')),
    CHECK (source <> 'file' OR import_id IS NOT NULL),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, import_id) REFERENCES bank_imports (tenant_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX bank_transactions_dedupe_idx ON bank_transactions (account_id, dedupe_key) WHERE dedupe_key <> '';
CREATE INDEX bank_transactions_account_date_idx ON bank_transactions (tenant_id, account_id, booking_date DESC);

-- How a shop's own CSV export of an account reads: which column holds
-- what (0-based; NULL when the file has none), the separator, the decimal
-- mark and the date layout. Kept once per account and used on every
-- later import of a CSV that is not a known format.
CREATE TABLE bank_csv_mappings (
    account_id         UUID        PRIMARY KEY,
    tenant_id          UUID        NOT NULL,
    delimiter          TEXT        NOT NULL CHECK (delimiter IN (',', ';', E'\t', '|')),
    decimal_comma      BOOLEAN     NOT NULL DEFAULT FALSE,
    date_format        TEXT        NOT NULL CHECK (date_format IN ('yyyy-mm-dd', 'dd-mm-yyyy', 'dd/mm/yyyy', 'mm/dd/yyyy', 'dd.mm.yyyy', 'yyyymmdd')),
    skip_rows          INTEGER     NOT NULL DEFAULT 1 CHECK (skip_rows BETWEEN 0 AND 20),
    date_column        INTEGER     NOT NULL CHECK (date_column >= 0),
    amount_column      INTEGER     CHECK (amount_column >= 0),
    debit_column       INTEGER     CHECK (debit_column >= 0),
    credit_column      INTEGER     CHECK (credit_column >= 0),
    counterparty_column INTEGER    CHECK (counterparty_column >= 0),
    iban_column        INTEGER     CHECK (iban_column >= 0),
    description_column INTEGER     CHECK (description_column >= 0),
    reference_column   INTEGER     CHECK (reference_column >= 0),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((amount_column IS NOT NULL) <> (debit_column IS NOT NULL AND credit_column IS NOT NULL)),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE financial_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE financial_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON financial_accounts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bank_imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_imports FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_imports
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bank_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_transactions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_transactions
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bank_csv_mappings ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_csv_mappings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_csv_mappings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE bank_csv_mappings;
DROP TABLE bank_transactions;
DROP TABLE bank_imports;
DROP TRIGGER financial_accounts_ledger ON financial_accounts;
DROP FUNCTION financial_account_ledger_is_liquid();
DROP TABLE financial_accounts;
