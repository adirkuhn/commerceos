-- +goose Up

-- A phone signed in to the shop with the CommerceOS app. The app keeps
-- an opaque device token that never expires and trades it for a short
-- access token (POST /iam/devices/session) until the device is revoked.
-- Only the sha256 of the token is stored.
--
-- role is the role of the sign-in that connected the phone; sessions
-- carry it. Users live in lm2, so when the Users page changes a user's
-- role, blocks or removes them, it revokes all of that user's devices
-- and the phone signs in again. last_seen_at moves at most once an hour.
CREATE TABLE iam_devices (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    user_id           UUID        NOT NULL,
    name              TEXT        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    role              TEXT        NOT NULL,
    token_hash        TEXT        NOT NULL UNIQUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at      TIMESTAMPTZ,
    revoked_at        TIMESTAMPTZ
);
CREATE INDEX iam_devices_user_idx ON iam_devices (tenant_id, user_id, created_at DESC);
CREATE INDEX iam_devices_tenant_idx ON iam_devices (tenant_id, created_at DESC);
ALTER TABLE iam_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE iam_devices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON iam_devices
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- A one-time code the /mobile-login page hands the app after the user
-- signed in (PKCE style): the app trades it, with the verifier of
-- code_challenge, for a device token within five minutes. Only the
-- sha256 of the code is stored; used_at is set by the first trade, right
-- or wrong, so a code never works twice.
CREATE TABLE iam_device_authorizations (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    user_id           UUID        NOT NULL,
    role              TEXT        NOT NULL,
    device_name       TEXT        NOT NULL CHECK (char_length(device_name) BETWEEN 1 AND 100),
    code_hash         TEXT        NOT NULL UNIQUE,
    code_challenge    TEXT        NOT NULL,
    expires_at        TIMESTAMPTZ NOT NULL,
    used_at           TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- A user's next authorization forgets their expired ones.
CREATE INDEX iam_device_authorizations_user_idx ON iam_device_authorizations (tenant_id, user_id, expires_at);
ALTER TABLE iam_device_authorizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE iam_device_authorizations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON iam_device_authorizations
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE iam_device_authorizations;
DROP TABLE iam_devices;
