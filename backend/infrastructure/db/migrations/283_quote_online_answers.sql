-- +goose Up

-- A workflow's quote section (domain/workflows QuoteSettings): whether its
-- quotes can be answered online, how long their link stays valid, whether
-- the shop signs first, and whether an accepted quote becomes a sales
-- order by itself (with its stock from quote_order_warehouse_id).
ALTER TABLE warehouses ADD CONSTRAINT warehouses_tenant_id_key UNIQUE (tenant_id, id);
ALTER TABLE invoice_workflows
    ADD COLUMN quote_signing          BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN quote_link_days        INTEGER NOT NULL DEFAULT 30 CHECK (quote_link_days BETWEEN 1 AND 365),
    ADD COLUMN quote_shop_signs_first BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN quote_auto_order       BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN quote_order_warehouse_id UUID,
    ADD CONSTRAINT invoice_workflows_quote_order_warehouse_fkey FOREIGN KEY (tenant_id, quote_order_warehouse_id)
        REFERENCES warehouses (tenant_id, id) ON DELETE SET NULL (quote_order_warehouse_id),
    ADD CONSTRAINT invoice_workflows_quote_auto_order_check
        CHECK (NOT quote_auto_order OR quote_order_warehouse_id IS NOT NULL);

-- The email a quote is sent with to be answered online is a workflow text
-- of its own kind, per language.
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body', 'email_subject', 'email_body',
                    'quote_email_subject', 'quote_email_body'));

-- A quote's email can carry a link to answer it online; a planned one
-- makes its link when it goes out.
ALTER TABLE quote_sends ADD COLUMN online BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT quote_sends_online_by_email CHECK (NOT online OR method = 'email');

-- A quote's online answering (domain/quotes Online), one row per quote:
-- the link (only the SHA-256 of its token is kept; each new link replaces
-- the last), the shop's signature, and the customer's answer -- accepted
-- with a signature, or rejected with a reason. Its status is read from
-- here and never stored; the signed PDF is drawn from it when asked.
ALTER TABLE quotes ADD CONSTRAINT quotes_tenant_id_key UNIQUE (tenant_id, id);
CREATE TABLE quote_online_answers (
    quote_id         UUID        PRIMARY KEY,
    tenant_id        UUID        NOT NULL,
    token_hash       BYTEA       UNIQUE,
    link_expires_at  TIMESTAMPTZ,
    shop_signer_name TEXT,
    shop_signature   BYTEA,
    shop_signed_at   TIMESTAMPTZ,
    shop_signed_by   TEXT,
    answer           TEXT        CHECK (answer IN ('accepted', 'rejected')),
    answered_at      TIMESTAMPTZ,
    signer_name      TEXT,
    signer_email     TEXT,
    signature        BYTEA,
    signer_ip        TEXT,
    signer_agent     TEXT,
    reject_reason    TEXT,
    FOREIGN KEY (tenant_id, quote_id) REFERENCES quotes (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT quote_online_link CHECK ((token_hash IS NULL) = (link_expires_at IS NULL)),
    CONSTRAINT quote_online_shop CHECK (num_nulls(shop_signer_name, shop_signature, shop_signed_at, shop_signed_by) IN (0, 4)),
    CONSTRAINT quote_online_answered CHECK ((answer IS NULL) = (answered_at IS NULL)),
    -- An acceptance keeps who signed; a rejection only its reason.
    CONSTRAINT quote_online_signed CHECK (
        (answer = 'accepted') = (signer_name IS NOT NULL AND signer_email IS NOT NULL AND signature IS NOT NULL)
        AND (answer = 'accepted' OR num_nonnulls(signer_name, signer_email, signature, signer_ip, signer_agent) = 0)
        AND (answer = 'rejected' OR reject_reason IS NULL))
);
ALTER TABLE quote_online_answers ENABLE ROW LEVEL SECURITY;
ALTER TABLE quote_online_answers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON quote_online_answers
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE quote_online_answers;
ALTER TABLE quotes DROP CONSTRAINT quotes_tenant_id_key;
ALTER TABLE quote_sends DROP CONSTRAINT quote_sends_online_by_email, DROP COLUMN online;
DELETE FROM invoice_workflow_texts WHERE kind IN ('quote_email_subject', 'quote_email_body');
ALTER TABLE invoice_workflow_texts DROP CONSTRAINT invoice_workflow_texts_kind_check;
ALTER TABLE invoice_workflow_texts ADD CONSTRAINT invoice_workflow_texts_kind_check
    CHECK (kind IN ('payment', 'reminder_subject', 'reminder_body', 'email_subject', 'email_body'));
ALTER TABLE invoice_workflows
    DROP CONSTRAINT invoice_workflows_quote_auto_order_check,
    DROP CONSTRAINT invoice_workflows_quote_order_warehouse_fkey,
    DROP COLUMN quote_order_warehouse_id,
    DROP COLUMN quote_auto_order,
    DROP COLUMN quote_shop_signs_first,
    DROP COLUMN quote_link_days,
    DROP COLUMN quote_signing;
ALTER TABLE warehouses DROP CONSTRAINT warehouses_tenant_id_key;
