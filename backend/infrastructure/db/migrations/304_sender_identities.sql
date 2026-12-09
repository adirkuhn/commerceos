-- +goose Up

-- A shop's sender identities (domain/senders): other trading names the
-- same business sends documents as. The company profile stays the shop's
-- own identity and is not copied here: a NULL sender_identity_id on a
-- document or workflow is the company profile. Optional details left
-- NULL print the company's.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE sender_identities (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    trading_name        TEXT        NOT NULL CHECK (length(btrim(trading_name)) BETWEEN 1 AND 120),
    legal_name          TEXT        CHECK (length(legal_name) BETWEEN 1 AND 200),
    vat_number          TEXT        CHECK (vat_number ~ '^[A-Z]{2}[A-Z0-9]{2,13}$'),
    chamber_of_commerce TEXT        CHECK (length(chamber_of_commerce) BETWEEN 1 AND 200),
    street              TEXT        CHECK (length(street) BETWEEN 1 AND 200),
    house_number        TEXT        CHECK (length(house_number) BETWEEN 1 AND 200),
    postal_code         TEXT        CHECK (length(postal_code) BETWEEN 1 AND 200),
    city                TEXT        CHECK (length(city) BETWEEN 1 AND 200),
    country             TEXT        CHECK (country ~ '^[A-Z]{2}$'),
    email               TEXT        CHECK (length(email) BETWEEN 3 AND 200),
    reply_to            TEXT        CHECK (length(reply_to) BETWEEN 3 AND 200),
    phone               TEXT        CHECK (length(phone) BETWEEN 1 AND 200),
    website             TEXT        CHECK (length(website) BETWEEN 1 AND 200),
    iban                TEXT        CHECK (iban ~ '^[A-Z]{2}[0-9]{2}[A-Z0-9]{1,30}$'),
    bic                 TEXT        CHECK (bic ~ '^[A-Z0-9]{8}([A-Z0-9]{3})?$'),
    bank_account_name   TEXT        CHECK (length(bank_account_name) BETWEEN 1 AND 200),
    logo_type           TEXT        CHECK (logo_type IN ('image/png', 'image/jpeg')),
    logo_data           BYTEA       CHECK (octet_length(logo_data) <= 524288),
    archived_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((logo_type IS NULL) = (logo_data IS NULL)),
    -- A BIC or account holder belongs to an IBAN of the identity's own.
    CHECK (iban IS NOT NULL OR (bic IS NULL AND bank_account_name IS NULL))
);

-- Lets a (tenant_id, sender_identity_id) point here: the shop's own only.
ALTER TABLE sender_identities ADD CONSTRAINT sender_identities_tenant_id_key UNIQUE (tenant_id, id);
-- Trading names are unique among the identities in use.
CREATE UNIQUE INDEX sender_identities_active_name ON sender_identities (tenant_id, lower(trading_name)) WHERE archived_at IS NULL;

ALTER TABLE sender_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE sender_identities FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sender_identities
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Who sends: a workflow's identity is what its drafts print as; a
-- document's is its own choice, and an issued invoice or final quote keeps
-- the one it went out with. Identities are archived, never deleted;
-- RESTRICT keeps a document from losing its sender.
ALTER TABLE invoice_workflows ADD COLUMN sender_identity_id UUID;
ALTER TABLE invoice_workflows ADD CONSTRAINT invoice_workflows_sender_identity_fkey FOREIGN KEY (tenant_id, sender_identity_id)
    REFERENCES sender_identities (tenant_id, id) ON DELETE RESTRICT;
ALTER TABLE invoices ADD COLUMN sender_identity_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_sender_identity_fkey FOREIGN KEY (tenant_id, sender_identity_id)
    REFERENCES sender_identities (tenant_id, id) ON DELETE RESTRICT;
ALTER TABLE quotes ADD COLUMN sender_identity_id UUID;
ALTER TABLE quotes ADD CONSTRAINT quotes_sender_identity_fkey FOREIGN KEY (tenant_id, sender_identity_id)
    REFERENCES sender_identities (tenant_id, id) ON DELETE RESTRICT;
ALTER TABLE sales_orders ADD COLUMN sender_identity_id UUID;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_sender_identity_fkey FOREIGN KEY (tenant_id, sender_identity_id)
    REFERENCES sender_identities (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX invoices_sender_identity_idx ON invoices (tenant_id, sender_identity_id) WHERE sender_identity_id IS NOT NULL;
CREATE INDEX quotes_sender_identity_idx ON quotes (tenant_id, sender_identity_id) WHERE sender_identity_id IS NOT NULL;
CREATE INDEX sales_orders_sender_identity_idx ON sales_orders (tenant_id, sender_identity_id) WHERE sender_identity_id IS NOT NULL;

-- An issued invoice keeps its sender, as it keeps its payment text.
-- +goose StatementBegin
CREATE FUNCTION invoices_sender_identity_fixed() RETURNS trigger AS $$
BEGIN
    IF OLD.status = 'issued' AND NEW.sender_identity_id IS DISTINCT FROM OLD.sender_identity_id THEN
        RAISE EXCEPTION 'the sender of an issued invoice cannot change' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'invoices_sender_identity_fixed';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER invoices_sender_identity_fixed BEFORE UPDATE OF sender_identity_id ON invoices
    FOR EACH ROW EXECUTE FUNCTION invoices_sender_identity_fixed();

-- +goose Down
DROP TRIGGER IF EXISTS invoices_sender_identity_fixed ON invoices;
DROP FUNCTION IF EXISTS invoices_sender_identity_fixed();
ALTER TABLE sales_orders DROP COLUMN IF EXISTS sender_identity_id;
ALTER TABLE quotes DROP COLUMN IF EXISTS sender_identity_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS sender_identity_id;
ALTER TABLE invoice_workflows DROP COLUMN IF EXISTS sender_identity_id;
DROP TABLE IF EXISTS sender_identities;
