-- +goose Up
-- #329: a payment provider account reads its payout reports automatically
-- through the shop's connection to the provider, from sync_from on.
CREATE TABLE provider_payout_syncs (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL,
    account_id      UUID        NOT NULL UNIQUE,
    connection_id   UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    sync_from       DATE        NOT NULL,
    synced_to       TIMESTAMPTZ,
    behind          BOOLEAN     NOT NULL DEFAULT false,
    pending_run_id  TEXT        NOT NULL DEFAULT '' CHECK (char_length(pending_run_id) <= 200),
    pending_from    TIMESTAMPTZ,
    pending_to      TIMESTAMPTZ,
    last_synced_at  TIMESTAMPTZ,
    last_error_code TEXT        NOT NULL DEFAULT '' CHECK (char_length(last_error_code) <= 100),
    failures        INTEGER     NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, account_id) REFERENCES financial_accounts (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE provider_payout_syncs ENABLE ROW LEVEL SECURITY;
ALTER TABLE provider_payout_syncs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON provider_payout_syncs
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Looks every 15 minutes: a report being made is asked for, and each
-- account reads once a day once caught up (domain: PayoutSync.Due).
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('payout_report_sync', true, 15)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'payout_report_sync';
DROP TABLE provider_payout_syncs;
