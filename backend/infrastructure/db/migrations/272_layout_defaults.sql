-- +goose Up

-- A default layout per type of document: quotes, orders and invoices
-- (credit notes print as invoices) may each default to another layout, or
-- share one. A type without a row prints in the shop's first layout.
CREATE TABLE document_layout_defaults (
    tenant_id UUID NOT NULL,
    kind      TEXT NOT NULL CHECK (kind IN ('quote', 'order', 'invoice')),
    layout_id UUID NOT NULL,
    PRIMARY KEY (tenant_id, kind),
    FOREIGN KEY (tenant_id, layout_id) REFERENCES document_layouts (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX document_layout_defaults_layout_idx ON document_layout_defaults (layout_id);

ALTER TABLE document_layout_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_layout_defaults FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON document_layout_defaults
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The shop's one default so far becomes the default for every type.
INSERT INTO document_layout_defaults (tenant_id, kind, layout_id)
SELECT l.tenant_id, k.kind, l.id
FROM document_layouts l CROSS JOIN (VALUES ('quote'), ('order'), ('invoice')) AS k (kind)
WHERE l.is_default;

DROP INDEX document_layouts_one_default;
ALTER TABLE document_layouts DROP COLUMN is_default;

-- +goose Down
ALTER TABLE document_layouts ADD COLUMN is_default BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE document_layouts l SET is_default = TRUE
FROM document_layout_defaults d WHERE d.layout_id = l.id AND d.kind = 'invoice';
CREATE UNIQUE INDEX document_layouts_one_default ON document_layouts (tenant_id) WHERE is_default;
DROP TABLE document_layout_defaults;
