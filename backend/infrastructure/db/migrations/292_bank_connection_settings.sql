-- +goose Up

-- A shop's own set-up for live bank connections (domain/banking), made in
-- Settings > Bank connections by an owner or admin. Nothing is read while
-- enabled is false, Revolut Business keys included. Enable Banking needs
-- the shop's application id and its RSA private key; the key is sealed
-- with the integrations secret (internal/crypto) and never shown again.
-- What is shown of it (its fingerprint) is worked out from the key.
CREATE TABLE bank_connection_settings (
    tenant_id                    UUID        PRIMARY KEY,
    enabled                      BOOLEAN     NOT NULL DEFAULT FALSE,
    enablebanking_app_id         TEXT        NOT NULL DEFAULT '' CHECK (char_length(enablebanking_app_id) <= 100),
    enablebanking_key_encrypted  TEXT        NOT NULL DEFAULT '',
    enablebanking_key_set_at     TIMESTAMPTZ,
    updated_at                   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((enablebanking_key_encrypted = '') = (enablebanking_key_set_at IS NULL))
);

ALTER TABLE bank_connection_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_connection_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON bank_connection_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE bank_connection_settings;
