-- +goose Up

-- One bank transaction can reach an account from more than one source: a
-- bookkeeping import or a hand-typed row, a statement file, a live
-- connection. A row keeps its own source's key in bank_transactions.
-- dedupe_key; each other source that delivered the same transaction later
-- leaves its key here, on the row it adopted, so its next run skips it
-- instead of adding a second row. A key is unique per account across both
-- places (the application checks both before adding).
--
-- account_id is the transaction's, held here for the per-account key
-- uniqueness; the composite foreign key keeps the two equal.
ALTER TABLE bank_transactions ADD CONSTRAINT bank_transactions_account_id_key UNIQUE (tenant_id, account_id, id);

CREATE TABLE bank_transaction_sources (
    tenant_id      UUID        NOT NULL,
    account_id     UUID        NOT NULL,
    transaction_id UUID        NOT NULL,
    source         TEXT        NOT NULL CHECK (source IN ('file', 'api')),
    dedupe_key     TEXT        NOT NULL CHECK (dedupe_key <> ''),
    -- The import that delivered the key; undoing it forgets the key, not
    -- the transaction. NULL for a key moved over by a merge of an import
    -- since undone.
    import_id      UUID,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, dedupe_key),
    FOREIGN KEY (tenant_id, account_id, transaction_id) REFERENCES bank_transactions (tenant_id, account_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, import_id) REFERENCES bank_imports (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX bank_transaction_sources_transaction_idx ON bank_transaction_sources (transaction_id, source);
CREATE INDEX bank_transaction_sources_import_idx ON bank_transaction_sources (import_id) WHERE import_id IS NOT NULL;

ALTER TABLE bank_transaction_sources ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_transaction_sources FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_transaction_sources
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Rows of an import that were already on the account from another source.
ALTER TABLE bank_imports ADD COLUMN adopted INTEGER NOT NULL DEFAULT 0 CHECK (adopted >= 0);

-- sync_from: the first booking day read, when the shop chose to start
-- after what the account already held. reported_balance_*: the booked
-- balance the bank last reported, for the day it is for.
ALTER TABLE bank_connection_accounts
    ADD COLUMN sync_from DATE,
    ADD COLUMN reported_balance_minor BIGINT,
    ADD COLUMN reported_balance_on DATE,
    ADD CONSTRAINT bank_connection_accounts_reported_balance_chk
        CHECK ((reported_balance_minor IS NULL) = (reported_balance_on IS NULL));

-- +goose Down
ALTER TABLE bank_connection_accounts
    DROP CONSTRAINT bank_connection_accounts_reported_balance_chk,
    DROP COLUMN reported_balance_on,
    DROP COLUMN reported_balance_minor,
    DROP COLUMN sync_from;
ALTER TABLE bank_imports DROP COLUMN adopted;
DROP TABLE bank_transaction_sources;
ALTER TABLE bank_transactions DROP CONSTRAINT bank_transactions_account_id_key;
