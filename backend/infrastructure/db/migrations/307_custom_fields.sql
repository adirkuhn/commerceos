-- +goose Up

-- A shop's own extra fields (domain/customfields) on its customers,
-- suppliers, quotes, sales orders, invoices and incoming documents.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
--
-- A definition says what the field is; labels are per language
-- ({"en": "...", "nl": "..."}) and a select field lists its options with
-- their own labels. Definitions are archived, never deleted while values
-- point at them.
CREATE TABLE custom_field_definitions (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    entity      TEXT        NOT NULL CHECK (entity IN ('customer', 'supplier', 'quote', 'sales_order', 'invoice', 'incoming_document')),
    key         TEXT        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
    labels      JSONB       NOT NULL CHECK (jsonb_typeof(labels) = 'object' AND labels <> '{}'::jsonb),
    type        TEXT        NOT NULL CHECK (type IN ('text', 'long_text', 'number', 'date', 'boolean', 'select', 'url', 'email')),
    options     JSONB       CHECK (jsonb_typeof(options) = 'array'),
    required    BOOLEAN     NOT NULL DEFAULT false,
    show_on_pdf BOOLEAN     NOT NULL DEFAULT false,
    position    INTEGER     NOT NULL DEFAULT 0,
    archived_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Only a select field has options, and it needs at least one.
    CHECK ((type = 'select') = (options IS NOT NULL)),
    CHECK (options IS NULL OR jsonb_array_length(options) > 0),
    UNIQUE (tenant_id, entity, key),
    UNIQUE (tenant_id, id)
);

CREATE INDEX custom_field_definitions_entity_idx ON custom_field_definitions (tenant_id, entity, position);

ALTER TABLE custom_field_definitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_field_definitions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON custom_field_definitions
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- One value per field and record, in the column of the field's type, so
-- values can be filtered and sorted as what they are: text, long text,
-- select (the option's key), url and email in value_text; number in
-- value_number; date in value_date; boolean in value_boolean. The record's
-- kind is the definition's entity and is not stored again here. An empty
-- value is no row.
CREATE TABLE custom_field_values (
    tenant_id     UUID        NOT NULL,
    definition_id UUID        NOT NULL,
    entity_id     UUID        NOT NULL,
    value_text    TEXT        CHECK (length(value_text) BETWEEN 1 AND 4000),
    value_number  NUMERIC(21, 6),
    value_date    DATE,
    value_boolean BOOLEAN,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, definition_id, entity_id),
    FOREIGN KEY (tenant_id, definition_id) REFERENCES custom_field_definitions (tenant_id, id) ON DELETE RESTRICT,
    CHECK (num_nonnulls(value_text, value_number, value_date, value_boolean) = 1)
);

CREATE INDEX custom_field_values_entity_idx ON custom_field_values (tenant_id, entity_id);

ALTER TABLE custom_field_values ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_field_values FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON custom_field_values
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- custom_field_entity_state is 'missing' when the shop has no such record,
-- 'fixed' when the record no longer changes (an issued invoice, a final
-- quote, a booked incoming document) and 'open' otherwise.
-- +goose StatementBegin
CREATE FUNCTION custom_field_entity_state(p_tenant UUID, p_entity TEXT, p_id UUID) RETURNS TEXT AS $$
DECLARE
    fixed BOOLEAN;
BEGIN
    CASE p_entity
        WHEN 'customer' THEN SELECT false INTO fixed FROM customers WHERE tenant_id = p_tenant AND id = p_id;
        WHEN 'supplier' THEN SELECT false INTO fixed FROM suppliers WHERE tenant_id = p_tenant AND id = p_id;
        WHEN 'sales_order' THEN SELECT false INTO fixed FROM sales_orders WHERE tenant_id = p_tenant AND id = p_id;
        WHEN 'quote' THEN SELECT number > 0 INTO fixed FROM quotes WHERE tenant_id = p_tenant AND id = p_id;
        WHEN 'invoice' THEN SELECT status = 'issued' INTO fixed FROM invoices WHERE tenant_id = p_tenant AND id = p_id;
        WHEN 'incoming_document' THEN SELECT status = 'booked' INTO fixed FROM incoming_documents WHERE tenant_id = p_tenant AND id = p_id;
        ELSE RETURN 'missing';
    END CASE;
    IF NOT FOUND THEN
        RETURN 'missing';
    END IF;
    RETURN CASE WHEN fixed THEN 'fixed' ELSE 'open' END;
END;
$$ LANGUAGE plpgsql STABLE;
-- +goose StatementEnd

-- A value belongs to a record of the definition's kind in the same shop,
-- in the column of the definition's type, and an issued invoice, final
-- quote or booked incoming document keeps the values it had. Once the
-- record itself is gone its values may go.
-- +goose StatementBegin
CREATE FUNCTION custom_field_values_check() RETURNS trigger AS $$
DECLARE
    def   custom_field_definitions%ROWTYPE;
    rec   custom_field_values%ROWTYPE;
    state TEXT;
    fits  BOOLEAN;
BEGIN
    IF TG_OP = 'DELETE' THEN rec := OLD; ELSE rec := NEW; END IF;
    SELECT * INTO def FROM custom_field_definitions WHERE tenant_id = rec.tenant_id AND id = rec.definition_id;
    state := custom_field_entity_state(rec.tenant_id, def.entity, rec.entity_id);
    IF TG_OP = 'DELETE' THEN
        IF state = 'fixed' THEN
            RAISE EXCEPTION 'the custom fields of an issued, final or booked document cannot change' USING ERRCODE = 'check_violation',
                CONSTRAINT = 'custom_field_values_fixed';
        END IF;
        RETURN OLD;
    END IF;
    IF state = 'missing' THEN
        RAISE EXCEPTION 'no % with this id', def.entity USING ERRCODE = 'foreign_key_violation',
            CONSTRAINT = 'custom_field_values_entity_fkey';
    END IF;
    IF state = 'fixed' THEN
        RAISE EXCEPTION 'the custom fields of an issued, final or booked document cannot change' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'custom_field_values_fixed';
    END IF;
    fits := CASE def.type
        WHEN 'number' THEN NEW.value_number IS NOT NULL
        WHEN 'date' THEN NEW.value_date IS NOT NULL
        WHEN 'boolean' THEN NEW.value_boolean IS NOT NULL
        ELSE NEW.value_text IS NOT NULL
    END;
    IF NOT fits THEN
        RAISE EXCEPTION 'a % field keeps its value in its own column', def.type USING ERRCODE = 'check_violation',
            CONSTRAINT = 'custom_field_values_type';
    END IF;
    IF def.type IN ('text', 'url', 'email', 'select') AND length(NEW.value_text) > 500 THEN
        RAISE EXCEPTION 'a % value is at most 500 characters', def.type USING ERRCODE = 'check_violation',
            CONSTRAINT = 'custom_field_values_type';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER custom_field_values_check BEFORE INSERT OR UPDATE OR DELETE ON custom_field_values
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_check();

-- A definition keeps its kind of record, and its type once it has values.
-- +goose StatementBegin
CREATE FUNCTION custom_field_definitions_fixed() RETURNS trigger AS $$
BEGIN
    IF NEW.entity IS DISTINCT FROM OLD.entity THEN
        RAISE EXCEPTION 'a custom field stays on its kind of record' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'custom_field_definitions_entity_fixed';
    END IF;
    IF NEW.type IS DISTINCT FROM OLD.type AND EXISTS (
        SELECT 1 FROM custom_field_values WHERE tenant_id = OLD.tenant_id AND definition_id = OLD.id) THEN
        RAISE EXCEPTION 'a custom field with values keeps its type' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'custom_field_definitions_type_fixed';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER custom_field_definitions_fixed BEFORE UPDATE OF entity, type ON custom_field_definitions
    FOR EACH ROW EXECUTE FUNCTION custom_field_definitions_fixed();

-- A deleted record takes its values with it.
-- +goose StatementBegin
CREATE FUNCTION custom_field_values_cleanup() RETURNS trigger AS $$
BEGIN
    DELETE FROM custom_field_values WHERE tenant_id = OLD.tenant_id AND entity_id = OLD.id;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER customers_custom_field_values_cleanup AFTER DELETE ON customers
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();
CREATE TRIGGER suppliers_custom_field_values_cleanup AFTER DELETE ON suppliers
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();
CREATE TRIGGER quotes_custom_field_values_cleanup AFTER DELETE ON quotes
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();
CREATE TRIGGER sales_orders_custom_field_values_cleanup AFTER DELETE ON sales_orders
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();
CREATE TRIGGER invoices_custom_field_values_cleanup AFTER DELETE ON invoices
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();
CREATE TRIGGER incoming_documents_custom_field_values_cleanup AFTER DELETE ON incoming_documents
    FOR EACH ROW EXECUTE FUNCTION custom_field_values_cleanup();

-- +goose Down
DROP TRIGGER IF EXISTS incoming_documents_custom_field_values_cleanup ON incoming_documents;
DROP TRIGGER IF EXISTS invoices_custom_field_values_cleanup ON invoices;
DROP TRIGGER IF EXISTS sales_orders_custom_field_values_cleanup ON sales_orders;
DROP TRIGGER IF EXISTS quotes_custom_field_values_cleanup ON quotes;
DROP TRIGGER IF EXISTS suppliers_custom_field_values_cleanup ON suppliers;
DROP TRIGGER IF EXISTS customers_custom_field_values_cleanup ON customers;
DROP FUNCTION IF EXISTS custom_field_values_cleanup();
DROP TABLE IF EXISTS custom_field_values;
DROP FUNCTION IF EXISTS custom_field_values_check();
DROP FUNCTION IF EXISTS custom_field_entity_state(UUID, TEXT, UUID);
DROP TABLE IF EXISTS custom_field_definitions;
DROP FUNCTION IF EXISTS custom_field_definitions_fixed();
