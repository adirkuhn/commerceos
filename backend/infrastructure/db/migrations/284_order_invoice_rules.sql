-- +goose Up

-- A workflow's order -> invoice rules (domain/workflows OrderRule): when an
-- order from one of the channels (sources; empty is any), paid one of the
-- ways (payment_methods; empty is any), reaches trigger_status, it gets an
-- invoice under the rule's workflow -- a draft, or issued and maybe emailed.
-- active_from is the day the rule was last turned on: older orders are left
-- alone. An order gets one invoice at most (invoices_tenant_sales_order_idx).
CREATE TABLE order_invoice_rules (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL,
    workflow_id     UUID        NOT NULL,
    name            TEXT        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    enabled         BOOLEAN     NOT NULL DEFAULT FALSE,
    sources         TEXT[]      NOT NULL DEFAULT '{}',
    payment_methods TEXT[]      NOT NULL DEFAULT '{}',
    trigger_status  TEXT        NOT NULL,
    action          TEXT        NOT NULL CHECK (action IN ('draft', 'issue')),
    send_email      BOOLEAN     NOT NULL DEFAULT FALSE,
    active_from     DATE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name),
    FOREIGN KEY (tenant_id, workflow_id) REFERENCES invoice_workflows (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT order_invoice_rules_email_issued CHECK (NOT send_email OR action = 'issue'),
    CONSTRAINT order_invoice_rules_active CHECK (NOT enabled OR active_from IS NOT NULL)
);
CREATE INDEX order_invoice_rules_tenant_idx ON order_invoice_rules (tenant_id, created_at) WHERE enabled;
ALTER TABLE order_invoice_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_invoice_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON order_invoice_rules
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE order_invoice_rules;
