-- +goose Up
-- #344: how a customer wants to be told about their shipments, and
-- whether their WhatsApp number is confirmed as theirs. A number set so
-- far came only from the customer writing to the shop on WhatsApp: it is
-- theirs, and they get tracking messages there and by email, as before.
ALTER TABLE customers
    ADD COLUMN tracking_channel TEXT NOT NULL DEFAULT ''
        CHECK (tracking_channel IN ('', 'email', 'whatsapp', 'both')),
    ADD COLUMN phone_confirmed_at TIMESTAMPTZ;
UPDATE customers SET phone_confirmed_at = date_created, tracking_channel = 'both' WHERE phone_e164 <> '';

-- Every change of a customer's contact details and preferences: who made
-- it, when, the value before and after. Kept here, not in the event
-- stream, as the values are personal.
CREATE TABLE customer_contact_changes (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    customer_id UUID        NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    field       TEXT        NOT NULL,
    old_value   TEXT        NOT NULL DEFAULT '',
    new_value   TEXT        NOT NULL DEFAULT '',
    actor       TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_customer_contact_changes_customer ON customer_contact_changes (tenant_id, customer_id, created_at DESC);

ALTER TABLE customer_contact_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_contact_changes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customer_contact_changes
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE customer_contact_changes;
ALTER TABLE customers DROP COLUMN phone_confirmed_at, DROP COLUMN tracking_channel;
