-- +goose Up
-- #387: a shop's own look in the built-in customer emails: one main colour
-- (#rrggbb, header and buttons) and the logo next to its name (the public
-- address CommerceOS gave the uploaded image). No row, or NULL: the look
-- the emails had before.
CREATE TABLE message_email_looks (
    tenant_id  UUID        PRIMARY KEY,
    color      TEXT        NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    logo_url   TEXT        NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE message_email_looks ENABLE ROW LEVEL SECURITY;
ALTER TABLE message_email_looks FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON message_email_looks
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE message_email_looks;
