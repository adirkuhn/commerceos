-- +goose Up

-- How each order confirmation went (or goes) to its customer: emailed, or
-- marked as sent by the shop itself (domain/docsend), as quote_sends does
-- for quotes. A planned email keeps whom it goes to and its words until it
-- is sent or cancelled, then forgets them; what was sent is the order's
-- own, so nothing else is copied. The document_scheduled_sends job
-- (migration 281) sends the planned ones.
CREATE TABLE sales_order_sends (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID        NOT NULL,
    sales_order_id UUID        NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    method         TEXT        NOT NULL CHECK (method IN ('email', 'manual')),
    recipients     TEXT[],
    subject        TEXT,
    body           TEXT,
    scheduled_for  TIMESTAMPTZ,
    sent_at        TIMESTAMPTZ,
    cancelled_at   TIMESTAMPTZ,
    created_by     TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Either sent, cancelled or still planned; only a planned email keeps
    -- its email, and only an email is planned.
    CONSTRAINT sales_order_sends_state CHECK (num_nonnulls(sent_at, cancelled_at) <= 1
        AND (sent_at IS NOT NULL OR scheduled_for IS NOT NULL)),
    CONSTRAINT sales_order_sends_email_kept CHECK ((recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
        = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL)),
    CONSTRAINT sales_order_sends_manual CHECK (method = 'email' OR scheduled_for IS NULL)
);
CREATE INDEX sales_order_sends_order_idx ON sales_order_sends (sales_order_id, created_at);
CREATE INDEX sales_order_sends_waiting_idx ON sales_order_sends (scheduled_for)
    WHERE sent_at IS NULL AND cancelled_at IS NULL;
ALTER TABLE sales_order_sends ENABLE ROW LEVEL SECURITY;
ALTER TABLE sales_order_sends FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sales_order_sends
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE sales_order_sends;
