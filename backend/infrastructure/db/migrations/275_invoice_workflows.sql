-- +goose Up

-- How a shop invoices (domain/workflows): a workflow sets the payment term
-- and the payment text under an invoice, per document language. One is the
-- shop's default; a shop without any invoices by the built-in standard
-- workflow, which is stored the first time the shop lists its workflows.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE invoice_workflows (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    name              TEXT        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    payment_term_days INTEGER     NOT NULL CHECK (payment_term_days BETWEEN 0 AND 365),
    is_default        BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Lets a document's (tenant_id, workflow_id) point here: a workflow of
    -- the same shop only.
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX invoice_workflows_tenant_name_idx ON invoice_workflows (tenant_id, lower(name));
CREATE UNIQUE INDEX invoice_workflows_one_default ON invoice_workflows (tenant_id) WHERE is_default;

-- A workflow's texts, one per language and kind ('payment' now; reminder
-- texts later). A language without one prints the standard text.
CREATE TABLE invoice_workflow_texts (
    tenant_id   UUID NOT NULL,
    workflow_id UUID NOT NULL,
    language    TEXT NOT NULL CHECK (language IN ('en', 'nl', 'pt-BR')),
    kind        TEXT NOT NULL CHECK (kind IN ('payment')),
    body        TEXT NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 1000),
    PRIMARY KEY (workflow_id, language, kind),
    FOREIGN KEY (tenant_id, workflow_id) REFERENCES invoice_workflows (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE invoice_workflows ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_workflows FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_workflows
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE invoice_workflow_texts ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_workflow_texts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON invoice_workflow_texts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The workflow a customer, an invoice or a recurring invoice follows; NULL
-- is the shop's default (an invoice made for a customer takes theirs). A
-- deleted workflow leaves them on the default.
ALTER TABLE customers ADD COLUMN workflow_id UUID;
ALTER TABLE customers ADD CONSTRAINT customers_workflow_fkey FOREIGN KEY (tenant_id, workflow_id)
    REFERENCES invoice_workflows (tenant_id, id) ON DELETE SET NULL (workflow_id);
ALTER TABLE invoices ADD COLUMN workflow_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_workflow_fkey FOREIGN KEY (tenant_id, workflow_id)
    REFERENCES invoice_workflows (tenant_id, id) ON DELETE SET NULL (workflow_id);
ALTER TABLE recurring_invoices ADD COLUMN workflow_id UUID;
ALTER TABLE recurring_invoices ADD CONSTRAINT recurring_invoices_workflow_fkey FOREIGN KEY (tenant_id, workflow_id)
    REFERENCES invoice_workflows (tenant_id, id) ON DELETE SET NULL (workflow_id);

-- +goose Down
ALTER TABLE recurring_invoices DROP COLUMN workflow_id;
ALTER TABLE invoices DROP COLUMN workflow_id;
ALTER TABLE customers DROP COLUMN workflow_id;
DROP TABLE invoice_workflow_texts;
DROP TABLE invoice_workflows;
