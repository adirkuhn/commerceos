-- +goose Up
-- Imports from Moneybird run in a lane of their own in the scheduler, not
-- as a scheduled job: a run works for minutes, and the other jobs must not
-- wait behind it.
DELETE FROM scheduled_jobs WHERE job_key = 'moneybird_import';

-- The shop's Moneybird API token, kept encrypted so an import can start
-- or resume without pasting it again. It is never sent back; set_at says
-- that one is saved. Removing it deletes the row.
CREATE TABLE moneybird_import_settings (
    tenant_id        UUID        PRIMARY KEY,
    token_encrypted  TEXT        NOT NULL CHECK (token_encrypted <> ''),
    set_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE moneybird_import_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_import_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_import_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE moneybird_import_settings;
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('moneybird_import', TRUE, 1)
    ON CONFLICT (job_key) DO NOTHING;
