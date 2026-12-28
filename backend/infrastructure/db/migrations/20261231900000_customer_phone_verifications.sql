-- +goose Up
-- #344: one-time codes sent by WhatsApp to confirm a number is the
-- customer's. Only the code's hash is kept; rows also count the codes sent
-- per number and per customer for the rate limit.
CREATE TABLE customer_phone_verifications (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    customer_id  UUID        NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    phone_e164   TEXT        NOT NULL,
    code_hash    BYTEA       NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    attempts     INT         NOT NULL DEFAULT 0,
    confirmed_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_customer_phone_verifications_phone ON customer_phone_verifications (tenant_id, phone_e164, created_at);
CREATE INDEX idx_customer_phone_verifications_customer ON customer_phone_verifications (tenant_id, customer_id, created_at);

ALTER TABLE customer_phone_verifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_phone_verifications FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customer_phone_verifications
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE customer_phone_verifications;
