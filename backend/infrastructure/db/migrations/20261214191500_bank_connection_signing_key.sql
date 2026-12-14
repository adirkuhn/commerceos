-- +goose Up

-- A Revolut Business key made with a signing key needs every request
-- signed (Ed25519). The private key is kept sealed (internal/crypto) on the
-- connection; its public key, which the shop uploads in Revolut's API
-- Console, is derived from it and not stored. A Revolut connection may
-- hold only the signing key while the shop makes the API key with its
-- public key; it is pending until the key is pasted.
ALTER TABLE bank_connections ADD COLUMN signing_key_encrypted TEXT NOT NULL DEFAULT '';
ALTER TABLE bank_connections DROP CONSTRAINT bank_connections_check;
ALTER TABLE bank_connections ADD CONSTRAINT bank_connections_keys_check CHECK (
    CASE provider
        WHEN 'revolut' THEN key_encrypted <> '' OR signing_key_encrypted <> ''
        ELSE key_encrypted = '' AND signing_key_encrypted = ''
    END);

-- +goose Down
DELETE FROM bank_connections WHERE provider = 'revolut' AND key_encrypted = '';
ALTER TABLE bank_connections DROP CONSTRAINT bank_connections_keys_check;
ALTER TABLE bank_connections DROP COLUMN signing_key_encrypted;
ALTER TABLE bank_connections ADD CONSTRAINT bank_connections_check CHECK ((provider = 'revolut') = (key_encrypted <> ''));
