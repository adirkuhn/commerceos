-- +goose Up

-- #402: the Woo category last sent to each Woo product ('' a product sent
-- without one). WooCommerce replaces a product's category list with the
-- one sent: a sync sends categories only when the CommerceOS one changed,
-- and then takes out only this one, keeping the categories the shop added.
CREATE TABLE woo_product_categories_sent (
    tenant_id       UUID        NOT NULL,
    connection_id   UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    external_id     TEXT        NOT NULL CHECK (external_id <> ''),
    woo_category_id TEXT        NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, external_id)
);

ALTER TABLE woo_product_categories_sent ENABLE ROW LEVEL SECURITY;
ALTER TABLE woo_product_categories_sent FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON woo_product_categories_sent
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE woo_product_categories_sent;
