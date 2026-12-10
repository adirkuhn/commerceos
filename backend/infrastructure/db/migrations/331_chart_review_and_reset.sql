-- +goose Up

-- A chart the shop set up itself waits for the shop to check which
-- account each use books to: nothing is posted until confirmed_at is set.
-- Charts set up before this, and those the import sets up, are confirmed
-- (the default), so nothing changes for them.
ALTER TABLE chart_setups ADD COLUMN confirmed_at TIMESTAMPTZ DEFAULT NOW();
UPDATE chart_setups SET confirmed_at = set_up_at;

-- Entries of the shop's own (by hand, opening balances, imports, year
-- closing): whether there are any decides if a chart can be reset.
CREATE INDEX journal_entries_own_idx ON journal_entries (tenant_id) WHERE kind NOT IN ('auto', 'reversal');

-- Resetting a chart removes the entries posting made from it. The
-- journal stays append-only otherwise: a delete goes through only in a
-- transaction that set app.journal_reset to the row's own shop.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND current_setting('app.journal_reset', true) = OLD.tenant_id::text THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'JOURNAL_APPEND_ONLY: % on % is not allowed; post a reversal instead', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'JOURNAL_APPEND_ONLY: % on % is not allowed; post a reversal instead', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd
DROP INDEX journal_entries_own_idx;
ALTER TABLE chart_setups DROP COLUMN confirmed_at;
