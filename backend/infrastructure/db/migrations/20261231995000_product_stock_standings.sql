-- +goose Up
-- #341: each product's last stock standing (normal, low, out), so staff
-- are alerted once as its stock crosses a line, and again only after it
-- went back above it.
CREATE TABLE product_stock_standings (
    tenant_id  UUID        NOT NULL,
    product_id UUID        PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
    standing   TEXT        NOT NULL CHECK (standing IN ('normal', 'low', 'out')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE product_stock_standings ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_stock_standings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON product_stock_standings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Every product starts at its standing now: one already low or out when
-- this is released does not alert until it crosses a line again. Same
-- lines as the Low/Out filter (default threshold 10).
INSERT INTO product_stock_standings (tenant_id, product_id, standing)
SELECT p.tenant_id, p.id,
       CASE WHEN st.total <= 0 THEN 'out'
            WHEN st.threshold > 0 AND st.total <= st.threshold THEN 'low'
            ELSE 'normal' END
FROM products p
CROSS JOIN LATERAL (
    SELECT (SELECT COALESCE(SUM(sm.quantity_delta), 0) FROM stock_movements sm
              JOIN skus s ON s.id = sm.sku_id JOIN variants v ON v.id = s.variant_id
             WHERE v.product_id = p.id) AS total,
           COALESCE(p.low_stock_threshold,
                    (SELECT ts.low_stock_threshold FROM tenant_settings ts WHERE ts.tenant_id = p.tenant_id), 10) AS threshold
) st;

-- +goose Down
DROP TABLE product_stock_standings;
