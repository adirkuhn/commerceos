-- +goose Up

-- A quote is saved as it is written; it takes its number only when it is
-- made final. A quote without a number is a draft.
ALTER TABLE quotes ALTER COLUMN number DROP NOT NULL;

-- A sales order being written by hand, saved as it is typed. It is kept
-- apart from sales_orders on purpose: until it is confirmed it has no
-- number and takes no stock, and nothing that reads orders (picking,
-- channels, reports) sees it. content is the order form as it stands --
-- possibly incomplete -- in the shape POST /sales-orders takes.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE sales_order_drafts (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL,
    content    JSONB       NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX sales_order_drafts_tenant_updated_idx ON sales_order_drafts (tenant_id, updated_at DESC);

ALTER TABLE sales_order_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE sales_order_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sales_order_drafts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE IF EXISTS sales_order_drafts;
SELECT set_config('app.current_tenant', 'bypass_rls', true);
DELETE FROM quotes WHERE number IS NULL;
ALTER TABLE quotes ALTER COLUMN number SET NOT NULL;
