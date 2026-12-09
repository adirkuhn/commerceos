-- +goose Up

-- Tax lives in one place: the shop's VAT codes (domain/vat). Tax classes
-- and their per-country rates are folded into them -- each class becomes
-- the shop's active sales VAT code with the same rate (its rate in the
-- shop's tax country, else any), a new code when there is none -- and
-- everything that pointed at a class now points at that code. The
-- default class's code becomes the shop's default sales code: what a
-- product without its own code is sold at.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

ALTER TABLE vat_codes ADD COLUMN is_default BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX vat_codes_one_default_idx ON vat_codes (tenant_id) WHERE is_default;

CREATE TEMP TABLE class_code (class_id UUID PRIMARY KEY, tenant_id UUID, name TEXT, is_default BOOLEAN, rate INTEGER, code_id UUID) ON COMMIT DROP;

INSERT INTO class_code (class_id, tenant_id, name, is_default, rate)
SELECT DISTINCT ON (c.id) c.id, c.tenant_id, c.name, c.is_default, COALESCE(r.rate_basis_points, 0)
FROM tax_classes c
LEFT JOIN tax_rates r ON r.tax_class_id = c.id
LEFT JOIN tenant_settings s ON s.tenant_id = c.tenant_id
ORDER BY c.id, (r.country IS NOT DISTINCT FROM s.default_tax_country) DESC, r.country;

UPDATE class_code cc SET code_id = (
    SELECT v.id FROM vat_codes v
    WHERE v.tenant_id = cc.tenant_id AND v.kind = 'sales' AND v.active AND v.rate_basis_points = cc.rate
    ORDER BY v.position LIMIT 1);

-- +goose StatementBegin
DO $$
DECLARE r RECORD;
BEGIN
    FOR r IN SELECT * FROM class_code WHERE code_id IS NULL LOOP
        INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
        VALUES (r.tenant_id, '', r.name, 'sales', r.rate, '[]',  TRUE,
                100 + (SELECT COUNT(*) FROM vat_codes WHERE tenant_id = r.tenant_id))
        RETURNING id INTO r.code_id;
        UPDATE class_code SET code_id = r.code_id WHERE class_id = r.class_id;
    END LOOP;
END $$;
-- +goose StatementEnd

UPDATE vat_codes v SET is_default = TRUE
FROM (SELECT DISTINCT ON (tenant_id) tenant_id, code_id FROM class_code WHERE is_default ORDER BY tenant_id, class_id) d
WHERE v.id = d.code_id;

-- A shop without tax classes sells at its standard sales rate.
UPDATE vat_codes SET is_default = TRUE
WHERE key = 'sales_high' AND tenant_id NOT IN (SELECT tenant_id FROM vat_codes WHERE is_default);

-- Products, order lines and channel links point at the code.
ALTER TABLE skus ADD COLUMN vat_code_id UUID REFERENCES vat_codes (id) ON DELETE SET NULL;
UPDATE skus s SET vat_code_id = cc.code_id FROM class_code cc WHERE s.tax_class_id = cc.class_id;
ALTER TABLE skus DROP COLUMN tax_class_id;

ALTER TABLE sales_order_line_items ADD COLUMN vat_code_id UUID REFERENCES vat_codes (id) ON DELETE SET NULL;
UPDATE sales_order_line_items li SET vat_code_id = cc.code_id FROM class_code cc WHERE li.tax_class_id = cc.class_id;
ALTER TABLE sales_order_line_items DROP COLUMN tax_class_id;

ALTER TABLE external_tax_class_links ADD COLUMN vat_code_id UUID REFERENCES vat_codes (id) ON DELETE CASCADE;
UPDATE external_tax_class_links l SET vat_code_id = cc.code_id FROM class_code cc WHERE l.tax_class_id = cc.class_id;
DELETE FROM external_tax_class_links WHERE vat_code_id IS NULL;
ALTER TABLE external_tax_class_links ALTER COLUMN vat_code_id SET NOT NULL;
ALTER TABLE external_tax_class_links DROP COLUMN tax_class_id;
CREATE INDEX external_tax_class_links_vat_code_idx ON external_tax_class_links (vat_code_id);

-- Open carts keep their lines' classification: the JSON key is renamed
-- and each class id swapped for its code.
-- +goose StatementBegin
DO $$
DECLARE r RECORD;
BEGIN
    UPDATE storefront_carts SET items = replace(items::text, '"TaxClassID"', '"VATCodeID"')::jsonb;
    UPDATE whatsapp_conversations SET cart = replace(cart::text, '"TaxClassID"', '"VATCodeID"')::jsonb;
    FOR r IN SELECT class_id, code_id FROM class_code LOOP
        UPDATE storefront_carts SET items = replace(items::text, r.class_id::text, r.code_id::text)::jsonb
        WHERE items::text LIKE '%' || r.class_id::text || '%';
        UPDATE whatsapp_conversations SET cart = replace(cart::text, r.class_id::text, r.code_id::text)::jsonb
        WHERE cart::text LIKE '%' || r.class_id::text || '%';
    END LOOP;
END $$;
-- +goose StatementEnd

DROP TABLE tax_rates;
DROP TABLE tax_classes;

-- +goose Down
-- Brings the tables and columns back, empty: which code was which class
-- is not kept.
CREATE TABLE tax_classes (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL,
    name        TEXT        NOT NULL,
    is_default  BOOLEAN     NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX tax_classes_tenant_id_idx ON tax_classes (tenant_id);
CREATE TABLE tax_rates (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    tax_class_id        UUID        NOT NULL REFERENCES tax_classes(id) ON DELETE CASCADE,
    country             TEXT        NOT NULL,
    rate_basis_points   INT         NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tax_rates_rate_basis_points_check CHECK (rate_basis_points >= 0),
    CONSTRAINT tax_rates_tenant_class_country_unique UNIQUE (tenant_id, tax_class_id, country)
);
CREATE INDEX tax_rates_tenant_id_idx ON tax_rates (tenant_id);
CREATE INDEX tax_rates_tax_class_id_idx ON tax_rates (tax_class_id);
ALTER TABLE tax_classes ENABLE ROW LEVEL SECURITY;
ALTER TABLE tax_classes FORCE ROW LEVEL SECURITY;
ALTER TABLE tax_rates ENABLE ROW LEVEL SECURITY;
ALTER TABLE tax_rates FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tax_classes
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
CREATE POLICY tenant_isolation ON tax_rates
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE skus ADD COLUMN tax_class_id UUID REFERENCES tax_classes(id) ON DELETE SET NULL;
ALTER TABLE skus DROP COLUMN vat_code_id;
ALTER TABLE sales_order_line_items ADD COLUMN tax_class_id UUID REFERENCES tax_classes(id) ON DELETE SET NULL;
ALTER TABLE sales_order_line_items DROP COLUMN vat_code_id;
SELECT set_config('app.current_tenant', 'bypass_rls', true);
DELETE FROM external_tax_class_links;
ALTER TABLE external_tax_class_links ADD COLUMN tax_class_id UUID NOT NULL REFERENCES tax_classes(id) ON DELETE CASCADE;
CREATE INDEX external_tax_class_links_tax_class_id_idx ON external_tax_class_links (tax_class_id);
ALTER TABLE external_tax_class_links DROP COLUMN vat_code_id;
DROP INDEX vat_codes_one_default_idx;
ALTER TABLE vat_codes DROP COLUMN is_default;
