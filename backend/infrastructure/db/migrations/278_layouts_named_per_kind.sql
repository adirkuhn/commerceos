-- +goose Up

-- A shop keeps several named layouts per type of document again, one of
-- each type its default, and a document may pick one of its type's
-- layouts (NULL: the type's default). Layouts made under 274 were the only
-- one of their type, so each becomes its type's default, named "Main".
ALTER TABLE document_layouts ADD COLUMN name TEXT;
UPDATE document_layouts SET name = 'Main';
ALTER TABLE document_layouts ALTER COLUMN name SET NOT NULL;
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 80);
ALTER TABLE document_layouts ADD COLUMN is_default BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE document_layouts SET is_default = TRUE;

DROP INDEX document_layouts_tenant_kind_idx;
CREATE UNIQUE INDEX document_layouts_tenant_kind_name_idx ON document_layouts (tenant_id, kind, lower(name));
CREATE UNIQUE INDEX document_layouts_one_default_idx ON document_layouts (tenant_id, kind) WHERE is_default;
-- Lets a document's (tenant_id, layout_id) point here: a layout of the
-- same shop.
ALTER TABLE document_layouts ADD CONSTRAINT document_layouts_tenant_id_key UNIQUE (tenant_id, id);

-- A document picks only a layout of its own type (credit notes print as
-- invoices): the trigger's argument is the type.
-- +goose StatementBegin
CREATE FUNCTION document_layout_of_kind() RETURNS trigger AS $$
BEGIN
    IF NEW.layout_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM document_layouts l
        WHERE l.tenant_id = NEW.tenant_id AND l.id = NEW.layout_id AND l.kind = TG_ARGV[0]) THEN
        RAISE EXCEPTION 'LAYOUT_WRONG_KIND' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- A deleted layout leaves its documents on their type's default.
ALTER TABLE invoices ADD COLUMN layout_id UUID;
ALTER TABLE invoices ADD CONSTRAINT invoices_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
CREATE TRIGGER invoices_layout_kind BEFORE INSERT OR UPDATE OF layout_id ON invoices
    FOR EACH ROW EXECUTE FUNCTION document_layout_of_kind('invoice');

ALTER TABLE recurring_invoices ADD COLUMN layout_id UUID;
ALTER TABLE recurring_invoices ADD CONSTRAINT recurring_invoices_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
CREATE TRIGGER recurring_invoices_layout_kind BEFORE INSERT OR UPDATE OF layout_id ON recurring_invoices
    FOR EACH ROW EXECUTE FUNCTION document_layout_of_kind('invoice');

ALTER TABLE quotes ADD COLUMN layout_id UUID;
ALTER TABLE quotes ADD CONSTRAINT quotes_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
CREATE TRIGGER quotes_layout_kind BEFORE INSERT OR UPDATE OF layout_id ON quotes
    FOR EACH ROW EXECUTE FUNCTION document_layout_of_kind('quote');

ALTER TABLE sales_orders ADD COLUMN layout_id UUID;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);
CREATE TRIGGER sales_orders_layout_kind BEFORE INSERT OR UPDATE OF layout_id ON sales_orders
    FOR EACH ROW EXECUTE FUNCTION document_layout_of_kind('order');

-- +goose Down
DROP TRIGGER sales_orders_layout_kind ON sales_orders;
ALTER TABLE sales_orders DROP COLUMN layout_id;
DROP TRIGGER quotes_layout_kind ON quotes;
ALTER TABLE quotes DROP COLUMN layout_id;
DROP TRIGGER recurring_invoices_layout_kind ON recurring_invoices;
ALTER TABLE recurring_invoices DROP COLUMN layout_id;
DROP TRIGGER invoices_layout_kind ON invoices;
ALTER TABLE invoices DROP COLUMN layout_id;
DROP FUNCTION document_layout_of_kind();

-- Back to one layout per type: each type keeps its default.
DELETE FROM document_layouts WHERE NOT is_default;
ALTER TABLE document_layouts DROP CONSTRAINT document_layouts_tenant_id_key;
DROP INDEX document_layouts_one_default_idx;
DROP INDEX document_layouts_tenant_kind_name_idx;
CREATE UNIQUE INDEX document_layouts_tenant_kind_idx ON document_layouts (tenant_id, kind);
ALTER TABLE document_layouts DROP COLUMN is_default;
ALTER TABLE document_layouts DROP COLUMN name;
