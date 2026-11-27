-- +goose Up

-- How a shop's documents look on paper (domain/layouts). One may be the
-- shop's default; without any, documents print in the first preset.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE document_layouts (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    name         TEXT        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    style        TEXT        NOT NULL CHECK (style IN ('classic', 'modern', 'compact')),
    accent_color TEXT        NOT NULL CHECK (accent_color ~ '^#[0-9a-f]{6}$'),
    font         TEXT        NOT NULL CHECK (font IN ('sans', 'serif')),
    logo_side    TEXT        NOT NULL CHECK (logo_side IN ('left', 'right')),
    address_side TEXT        NOT NULL CHECK (address_side IN ('left', 'right')),
    footer       TEXT        NOT NULL DEFAULT '' CHECK (length(footer) <= 500),
    logo_type    TEXT        CHECK (logo_type IN ('image/png', 'image/jpeg')),
    logo_data    BYTEA       CHECK (octet_length(logo_data) <= 524288),
    is_default   BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((logo_type IS NULL) = (logo_data IS NULL))
);

CREATE UNIQUE INDEX document_layouts_one_default ON document_layouts (tenant_id) WHERE is_default;
-- Lets a document's (tenant_id, layout_id) point here: a layout of the
-- same shop only.
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_tenant_id_key UNIQUE (tenant_id, id);
CREATE INDEX document_layouts_tenant_idx ON document_layouts (tenant_id, name);

ALTER TABLE document_layouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_layouts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON document_layouts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The layout a document prints in, the shop's own; NULL is the shop's
-- default. A deleted layout leaves its documents on the default.
ALTER TABLE invoices ADD COLUMN layout_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
ALTER TABLE quotes ADD COLUMN layout_id UUID;
ALTER TABLE quotes ADD CONSTRAINT quotes_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);

-- +goose Down
ALTER TABLE quotes DROP COLUMN layout_id;
ALTER TABLE invoices DROP COLUMN layout_id;
DROP TABLE IF EXISTS document_layouts;
