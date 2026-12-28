-- +goose Up
-- #344: confirming a customer's WhatsApp number, one row per try:
--   code: a one-time code sent by WhatsApp to the number the customer gave;
--   link: a token the customer sends the shop from their own WhatsApp (a
--         wa.me link), phone_e164 empty until they do.
-- Only the code's or token's hash is kept; code rows also count the codes
-- sent per number and per customer for the rate limit.
CREATE TABLE customer_phone_verifications (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    customer_id  UUID        NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    method       TEXT        NOT NULL DEFAULT 'code' CHECK (method IN ('code', 'link')),
    phone_e164   TEXT        NOT NULL DEFAULT '',
    code_hash    BYTEA       NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    attempts     INT         NOT NULL DEFAULT 0,
    confirmed_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_customer_phone_verifications_phone ON customer_phone_verifications (tenant_id, phone_e164, created_at);
CREATE INDEX idx_customer_phone_verifications_customer ON customer_phone_verifications (tenant_id, customer_id, created_at);
CREATE UNIQUE INDEX idx_customer_phone_verifications_link ON customer_phone_verifications (tenant_id, code_hash) WHERE method = 'link';

-- The shop's own WhatsApp number, for the wa.me link customers confirm with.
ALTER TABLE integration_connections ADD COLUMN whatsapp_shop_phone_e164 TEXT;

ALTER TABLE customer_phone_verifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_phone_verifications FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customer_phone_verifications
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
ALTER TABLE integration_connections DROP COLUMN whatsapp_shop_phone_e164;
DROP TABLE customer_phone_verifications;
