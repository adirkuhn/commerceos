-- +goose Up

-- The shop's books (domain/journal). An entry is posted once and never
-- changed or deleted: a mistake is cancelled by a reversal, an entry with
-- every line negated that points at the entry it reverses.
--
-- kind: manual (typed in), opening (the balances the books start from),
-- auto (posted from a document, named by source_type/source_id; posting a
-- document again after a reversal takes the next source_version) and
-- reversal (cancels reverses_entry_id).
CREATE TABLE journal_entries (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    kind              TEXT        NOT NULL CHECK (kind IN ('manual', 'opening', 'auto', 'reversal')),
    entry_date        DATE        NOT NULL,
    description       TEXT        NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    source_type       TEXT,
    source_id         UUID,
    source_version    INTEGER     CHECK (source_version >= 1),
    reverses_entry_id UUID,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    CHECK ((kind = 'auto') = (source_type IS NOT NULL)),
    CHECK ((source_type IS NULL) = (source_id IS NULL) AND (source_id IS NULL) = (source_version IS NULL)),
    CHECK (source_type IS NULL OR source_type ~ '^[a-z][a-z_]*[a-z]$'),
    CHECK ((kind = 'reversal') = (reverses_entry_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, reverses_entry_id) REFERENCES journal_entries (tenant_id, id) ON DELETE RESTRICT
);

-- A document's posting is stored once per version.
CREATE UNIQUE INDEX journal_entries_source_idx ON journal_entries (tenant_id, source_type, source_id, source_version)
    WHERE source_type IS NOT NULL;
-- An entry is reversed at most once.
CREATE UNIQUE INDEX journal_entries_reverses_idx ON journal_entries (reverses_entry_id) WHERE reverses_entry_id IS NOT NULL;
CREATE INDEX journal_entries_tenant_date_idx ON journal_entries (tenant_id, entry_date, created_at);

-- An entry's lines: a positive amount is a debit, a negative one a credit,
-- in minor units of the shop's currency.
CREATE TABLE journal_lines (
    id                UUID     PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID     NOT NULL,
    entry_id          UUID     NOT NULL,
    position          SMALLINT NOT NULL CHECK (position >= 0),
    ledger_account_id UUID     NOT NULL,
    amount_minor      BIGINT   NOT NULL CHECK (amount_minor <> 0),
    description       TEXT     NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    UNIQUE (entry_id, position),
    FOREIGN KEY (tenant_id, entry_id) REFERENCES journal_entries (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, ledger_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX journal_lines_account_idx ON journal_lines (tenant_id, ledger_account_id);

ALTER TABLE journal_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE journal_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON journal_entries
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE journal_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE journal_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON journal_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Every entry has two lines or more and its debits equal its credits,
-- checked when the transaction commits (or at SET CONSTRAINTS ...
-- IMMEDIATE), once all its lines are in.
-- +goose StatementBegin
CREATE FUNCTION journal_entry_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    eid   UUID;
    n     INTEGER;
    total NUMERIC;
BEGIN
    IF TG_TABLE_NAME = 'journal_entries' THEN
        eid := NEW.id;
    ELSE
        eid := NEW.entry_id;
    END IF;
    SELECT count(*), COALESCE(sum(amount_minor), 0) INTO n, total FROM journal_lines WHERE entry_id = eid;
    IF n < 2 OR total <> 0 THEN
        RAISE EXCEPTION 'UNBALANCED_ENTRY: journal entry % has % lines summing to %', eid, n, total
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER journal_entries_balanced AFTER INSERT ON journal_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journal_entry_balanced();
CREATE CONSTRAINT TRIGGER journal_lines_balanced AFTER INSERT ON journal_lines
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journal_entry_balanced();

-- Posted entries and lines are never changed or deleted.
-- +goose StatementBegin
CREATE FUNCTION journal_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'JOURNAL_APPEND_ONLY: % on % is not allowed; post a reversal instead', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER journal_entries_append_only BEFORE UPDATE OR DELETE ON journal_entries
    FOR EACH ROW EXECUTE FUNCTION journal_append_only();
CREATE TRIGGER journal_lines_append_only BEFORE UPDATE OR DELETE ON journal_lines
    FOR EACH ROW EXECUTE FUNCTION journal_append_only();

-- +goose Down
DROP TABLE journal_lines;
DROP TABLE journal_entries;
DROP FUNCTION journal_append_only();
DROP FUNCTION journal_entry_balanced();
