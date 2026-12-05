-- +goose Up

-- A document is emailed once. Before an email goes out its send is
-- claimed (claimed_at) in a committed transaction, so a second request,
-- a scheduler run or a cancel sees it is taken. Then it ends sent
-- (sent_at) or failed (failed_at). A claim that never ended is shown as
-- "unknown" after a while and never sent again by itself; that state is
-- read from claimed_at, not stored.
--
-- idempotency_key: one user action (a click, a bulk run) sends once; a
-- repeat with the same key gets the first send back.

-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['invoice_sends', 'quote_sends', 'sales_order_sends'] LOOP
        EXECUTE format('ALTER TABLE %I
            ADD COLUMN claimed_at      TIMESTAMPTZ,
            ADD COLUMN failed_at       TIMESTAMPTZ,
            ADD COLUMN idempotency_key TEXT CHECK (char_length(idempotency_key) BETWEEN 1 AND 100)', t);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', t, t || '_state');
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (
                num_nonnulls(sent_at, cancelled_at, failed_at) <= 1
            AND (sent_at IS NOT NULL OR scheduled_for IS NOT NULL OR claimed_at IS NOT NULL)
            AND (failed_at IS NULL OR claimed_at IS NOT NULL)
            AND (claimed_at IS NULL OR method = ''email'')
            AND (cancelled_at IS NULL OR claimed_at IS NULL))', t, t || '_state');
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', t, t || '_email_kept');
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (
            (recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
            = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL))', t, t || '_email_kept');
        EXECUTE format('CREATE UNIQUE INDEX %I ON %I (tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL',
            t || '_idempotency_key', t);
        EXECUTE format('DROP INDEX %I', t || '_waiting_idx');
        EXECUTE format('CREATE INDEX %I ON %I (scheduled_for) WHERE sent_at IS NULL AND cancelled_at IS NULL AND claimed_at IS NULL',
            t || '_waiting_idx', t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['invoice_sends', 'quote_sends', 'sales_order_sends'] LOOP
        -- Sends that never ended cannot be told apart from sent ones
        -- without these columns: they go, as does any failed send.
        EXECUTE format('DELETE FROM %I WHERE sent_at IS NULL AND (claimed_at IS NOT NULL OR failed_at IS NOT NULL)', t);
        EXECUTE format('DROP INDEX %I', t || '_waiting_idx');
        EXECUTE format('CREATE INDEX %I ON %I (scheduled_for) WHERE sent_at IS NULL AND cancelled_at IS NULL', t || '_waiting_idx', t);
        EXECUTE format('DROP INDEX %I', t || '_idempotency_key');
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', t, t || '_email_kept');
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK ((recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
            = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL))', t, t || '_email_kept');
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', t, t || '_state');
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (num_nonnulls(sent_at, cancelled_at) <= 1
            AND (sent_at IS NOT NULL OR scheduled_for IS NOT NULL))', t, t || '_state');
        EXECUTE format('ALTER TABLE %I DROP COLUMN claimed_at, DROP COLUMN failed_at, DROP COLUMN idempotency_key', t);
    END LOOP;
END $$;
-- +goose StatementEnd
