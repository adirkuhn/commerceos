-- +goose Up
-- #344: a request to change a customer's email address. The new address is
-- confirmed by a link sent to it, then staff approve or refuse it; until
-- then the old address stays in use. Only the link token's hash is kept.
CREATE TABLE customer_email_changes (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    customer_id  UUID        NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    old_email    TEXT        NOT NULL DEFAULT '',
    new_email    TEXT        NOT NULL,
    token_hash   BYTEA       NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'pending'
                             CHECK (status IN ('pending', 'confirmed', 'approved', 'refused', 'cancelled')),
    expires_at   TIMESTAMPTZ NOT NULL,
    requested_by TEXT        NOT NULL DEFAULT '',
    confirmed_at TIMESTAMPTZ,
    decided_at   TIMESTAMPTZ,
    decided_by   TEXT        NOT NULL DEFAULT '',
    reason       TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_customer_email_changes_token ON customer_email_changes (token_hash);
CREATE INDEX idx_customer_email_changes_customer ON customer_email_changes (tenant_id, customer_id, created_at DESC);
CREATE INDEX idx_customer_email_changes_open ON customer_email_changes (tenant_id, created_at DESC) WHERE status IN ('pending', 'confirmed');

ALTER TABLE customer_email_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_email_changes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customer_email_changes
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE customer_email_changes;
