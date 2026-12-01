-- +goose Up

-- One layout per type of document: a shop lays out its quotes, its sales
-- orders and its invoices (credit notes print as invoices), each at most
-- once; a type without one prints in the standard layout. Documents no
-- longer pick a layout of their own, and a layout no longer has a name.
ALTER TABLE document_layouts ADD COLUMN kind TEXT CHECK (kind IN ('quote', 'order', 'invoice'));

-- A layout that was the default for one type becomes that type's; one that
-- was the default for several is copied for each further type.
UPDATE document_layouts l SET kind = d.kind
FROM (SELECT DISTINCT ON (layout_id) layout_id, kind FROM document_layout_defaults
      ORDER BY layout_id, array_position(ARRAY['quote', 'order', 'invoice'], kind)) d
WHERE d.layout_id = l.id;

INSERT INTO document_layouts (tenant_id, kind, name, style, accent_color, font, logo_side, address_side, footer, logo_type, logo_data,
    logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr, created_at, updated_at)
SELECT l.tenant_id, d.kind, l.name, l.style, l.accent_color, l.font, l.logo_side, l.address_side, l.footer, l.logo_type, l.logo_data,
    l.logo_size, l.text_size, l.hidden_details, l.hidden_facts, l.hide_payment_text, l.show_payment_qr, l.created_at, l.updated_at
FROM document_layout_defaults d JOIN document_layouts l ON l.id = d.layout_id
WHERE d.kind <> l.kind;

-- Layouts no type defaulted to can no longer be reached.
ALTER TABLE invoices DROP COLUMN layout_id;
ALTER TABLE quotes DROP COLUMN layout_id;
ALTER TABLE sales_orders DROP COLUMN layout_id;
ALTER TABLE recurring_invoices DROP COLUMN layout_id;
DROP TABLE document_layout_defaults;
DELETE FROM document_layouts WHERE kind IS NULL;

ALTER TABLE document_layouts ALTER COLUMN kind SET NOT NULL;
ALTER TABLE document_layouts DROP CONSTRAINT document_layouts_tenant_id_key;
DROP INDEX document_layouts_tenant_idx;
ALTER TABLE document_layouts DROP COLUMN name;
CREATE UNIQUE INDEX document_layouts_tenant_kind_idx ON document_layouts (tenant_id, kind);

-- +goose Down
ALTER TABLE document_layouts ADD COLUMN name TEXT;
UPDATE document_layouts SET name = CASE kind WHEN 'quote' THEN 'Quotes' WHEN 'order' THEN 'Orders' ELSE 'Invoices' END;
ALTER TABLE document_layouts ALTER COLUMN name SET NOT NULL;
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 80);
DROP INDEX document_layouts_tenant_kind_idx;
CREATE INDEX document_layouts_tenant_idx ON document_layouts (tenant_id, name);
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_tenant_id_key UNIQUE (tenant_id, id);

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
INSERT INTO document_layout_defaults (tenant_id, kind, layout_id) SELECT tenant_id, kind, id FROM document_layouts;
ALTER TABLE document_layouts DROP COLUMN kind;

ALTER TABLE invoices ADD COLUMN layout_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
ALTER TABLE quotes ADD COLUMN layout_id UUID;
ALTER TABLE quotes ADD CONSTRAINT quotes_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
ALTER TABLE sales_orders ADD COLUMN layout_id UUID;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
ALTER TABLE recurring_invoices ADD COLUMN layout_id UUID;
ALTER TABLE recurring_invoices ADD CONSTRAINT recurring_invoices_tenant_id_layout_id_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
