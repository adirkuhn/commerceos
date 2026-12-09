-- +goose Up

-- Matching bank transactions (domain/banking). What a transaction is
-- matched with is never copied onto it: its state (unmatched, partly,
-- matched) is worked out from what points at it.
--
--   * a payment of a sales invoice or of an incoming document made from
--     the transaction carries bank_transaction_id; deleting that payment
--     undoes the match;
--   * a bank_allocations row books (part of) it on a ledger category or as
--     a transfer from or to another of the shop's accounts.
--
-- bank_link says how the match was made: by hand, automatically by the
-- RF payment reference, or by one of the shop's rules.

ALTER TABLE bank_transactions ADD CONSTRAINT bank_transactions_tenant_id_key UNIQUE (tenant_id, id);
ALTER TABLE bank_transactions DROP COLUMN processed;

ALTER TABLE invoice_payments
    ADD COLUMN bank_transaction_id UUID,
    ADD COLUMN bank_link TEXT NOT NULL DEFAULT '' CHECK (bank_link IN ('', 'manual', 'auto', 'rule')),
    ADD CONSTRAINT invoice_payments_bank_link_chk CHECK ((bank_transaction_id IS NULL) = (bank_link = '')),
    ADD CONSTRAINT invoice_payments_bank_transaction_fk FOREIGN KEY (tenant_id, bank_transaction_id)
        REFERENCES bank_transactions (tenant_id, id) ON DELETE RESTRICT;
CREATE INDEX invoice_payments_bank_transaction_idx ON invoice_payments (bank_transaction_id) WHERE bank_transaction_id IS NOT NULL;

ALTER TABLE incoming_document_payments
    ADD COLUMN bank_transaction_id UUID,
    ADD COLUMN bank_link TEXT NOT NULL DEFAULT '' CHECK (bank_link IN ('', 'manual', 'auto', 'rule')),
    ADD CONSTRAINT incoming_document_payments_bank_link_chk CHECK ((bank_transaction_id IS NULL) = (bank_link = '')),
    ADD CONSTRAINT incoming_document_payments_bank_transaction_fk FOREIGN KEY (tenant_id, bank_transaction_id)
        REFERENCES bank_transactions (tenant_id, id) ON DELETE RESTRICT;
CREATE INDEX incoming_document_payments_bank_transaction_idx ON incoming_document_payments (bank_transaction_id) WHERE bank_transaction_id IS NOT NULL;

-- A shop's own rule: a transaction that fits its conditions is suggested
-- for (or, with auto, booked on) a category or a transfer account.
-- Conditions left empty match anything; at least one must be set.
CREATE TABLE bank_rules (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             UUID        NOT NULL,
    name                  TEXT        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    position              INTEGER     NOT NULL DEFAULT 0,
    active                BOOLEAN     NOT NULL DEFAULT TRUE,
    direction             TEXT        NOT NULL DEFAULT '' CHECK (direction IN ('', 'in', 'out')),
    counterparty_contains TEXT        NOT NULL DEFAULT '' CHECK (char_length(counterparty_contains) <= 100),
    counterparty_iban     TEXT        NOT NULL DEFAULT '',
    description_contains  TEXT        NOT NULL DEFAULT '' CHECK (char_length(description_contains) <= 100),
    min_amount_minor      BIGINT      CHECK (min_amount_minor >= 0),
    max_amount_minor      BIGINT      CHECK (max_amount_minor >= 0),
    ledger_account_id     UUID,
    counter_account_id    UUID,
    auto                  BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name),
    CHECK ((ledger_account_id IS NULL) <> (counter_account_id IS NULL)),
    CHECK (min_amount_minor IS NULL OR max_amount_minor IS NULL OR min_amount_minor <= max_amount_minor),
    CHECK (counterparty_contains <> '' OR counterparty_iban <> '' OR description_contains <> ''
        OR min_amount_minor IS NOT NULL OR max_amount_minor IS NOT NULL),
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, counter_account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);

-- Part of a transaction booked on a ledger category, or moved from or to
-- another account of the shop (counter_account_id). amount_minor has the
-- transaction's sign.
CREATE TABLE bank_allocations (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID        NOT NULL,
    transaction_id     UUID        NOT NULL,
    amount_minor       BIGINT      NOT NULL CHECK (amount_minor <> 0),
    ledger_account_id  UUID,
    counter_account_id UUID,
    note               TEXT        NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    bank_link          TEXT        NOT NULL DEFAULT 'manual' CHECK (bank_link IN ('manual', 'rule')),
    rule_id            UUID,
    created_by         UUID,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((ledger_account_id IS NULL) <> (counter_account_id IS NULL)),
    CHECK ((bank_link = 'rule') = (rule_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, transaction_id) REFERENCES bank_transactions (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, counter_account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, rule_id) REFERENCES bank_rules (tenant_id, id) ON DELETE SET NULL (rule_id)
);

CREATE INDEX bank_allocations_transaction_idx ON bank_allocations (transaction_id);
CREATE INDEX bank_allocations_counter_idx ON bank_allocations (tenant_id, counter_account_id) WHERE counter_account_id IS NOT NULL;
CREATE INDEX bank_allocations_ledger_idx ON bank_allocations (tenant_id, ledger_account_id) WHERE ledger_account_id IS NOT NULL;

-- A transfer goes to another account than the transaction's own.
-- +goose StatementBegin
CREATE FUNCTION bank_allocation_counter_is_other() RETURNS trigger AS $$
BEGIN
    IF NEW.counter_account_id IS NOT NULL AND EXISTS (
        SELECT 1 FROM bank_transactions t WHERE t.id = NEW.transaction_id AND t.account_id = NEW.counter_account_id) THEN
        RAISE EXCEPTION 'BANK_TRANSFER_SAME_ACCOUNT' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER bank_allocations_counter BEFORE INSERT OR UPDATE ON bank_allocations
    FOR EACH ROW EXECUTE FUNCTION bank_allocation_counter_is_other();

ALTER TABLE bank_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_rules
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE bank_allocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_allocations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_allocations
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TRIGGER bank_allocations_counter ON bank_allocations;
DROP FUNCTION bank_allocation_counter_is_other();
DROP TABLE bank_allocations;
DROP TABLE bank_rules;
ALTER TABLE incoming_document_payments DROP COLUMN bank_link, DROP COLUMN bank_transaction_id;
ALTER TABLE invoice_payments DROP COLUMN bank_link, DROP COLUMN bank_transaction_id;
ALTER TABLE bank_transactions ADD COLUMN processed BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE bank_transactions DROP CONSTRAINT bank_transactions_tenant_id_key;
