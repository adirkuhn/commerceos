-- +goose Up

-- #389: the WooCommerce image id each media item has in a shop, so a
-- sync sends {id} instead of the file again (WooCommerce downloads every
-- src as a new file). One media item used by several Woo products (a
-- variant sent as a product of its own) is uploaded once.
CREATE TABLE woo_media_images (
    tenant_id     UUID        NOT NULL,
    connection_id UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    media_id      UUID        NOT NULL REFERENCES media(id) ON DELETE CASCADE,
    woo_image_id  BIGINT      NOT NULL CHECK (woo_image_id > 0),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, media_id)
);
CREATE INDEX idx_woo_media_images_media ON woo_media_images (media_id);

ALTER TABLE woo_media_images ENABLE ROW LEVEL SECURITY;
ALTER TABLE woo_media_images FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON woo_media_images
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- #389: the images last sent to a Woo product (its media, order and alt
-- texts, as one fingerprint): unchanged, a sync leaves images out of the
-- request and WooCommerce keeps what it has.
CREATE TABLE woo_product_images_sent (
    tenant_id     UUID        NOT NULL,
    connection_id UUID        NOT NULL REFERENCES integration_connections(id) ON DELETE RESTRICT,
    external_id   TEXT        NOT NULL CHECK (external_id <> ''),
    fingerprint   TEXT        NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, external_id)
);

ALTER TABLE woo_product_images_sent ENABLE ROW LEVEL SECURITY;
ALTER TABLE woo_product_images_sent FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON woo_product_images_sent
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE woo_product_images_sent;
DROP TABLE woo_media_images;
