-- +goose Up

-- External invoices: sales invoices made outside the shop (old software,
-- a marketplace, on paper) and recorded here so they are paid, chased and
-- counted like the shop's own. They keep the number they were given, so
-- the shop's own series and the external numbers are unique apart.
ALTER TABLE invoices ADD COLUMN external BOOLEAN NOT NULL DEFAULT FALSE;
-- The original, in file storage; its name is what it downloads as.
ALTER TABLE invoices ADD COLUMN file_url TEXT;
ALTER TABLE invoices ADD COLUMN file_name TEXT;

ALTER TABLE invoices ADD CONSTRAINT invoices_external_issued
    CHECK (NOT external OR status = 'issued');
ALTER TABLE invoices ADD CONSTRAINT invoices_external_alone
    CHECK (NOT external OR (credits_invoice_id IS NULL AND sales_order_id IS NULL AND recurring_invoice_id IS NULL));
ALTER TABLE invoices ADD CONSTRAINT invoices_file_external
    CHECK ((file_url IS NULL) = (file_name IS NULL) AND (external OR file_url IS NULL));

DROP INDEX invoices_tenant_number_idx;
CREATE UNIQUE INDEX invoices_tenant_number_idx ON invoices (tenant_id, number) WHERE number <> '' AND NOT external;
CREATE UNIQUE INDEX invoices_tenant_external_number_idx ON invoices (tenant_id, number) WHERE external;

-- +goose Down
DROP INDEX invoices_tenant_external_number_idx;
DELETE FROM invoices WHERE external;
DROP INDEX invoices_tenant_number_idx;
CREATE UNIQUE INDEX invoices_tenant_number_idx ON invoices (tenant_id, number) WHERE number <> '';
ALTER TABLE invoices DROP CONSTRAINT invoices_file_external;
ALTER TABLE invoices DROP CONSTRAINT invoices_external_alone;
ALTER TABLE invoices DROP CONSTRAINT invoices_external_issued;
ALTER TABLE invoices DROP COLUMN file_name;
ALTER TABLE invoices DROP COLUMN file_url;
ALTER TABLE invoices DROP COLUMN external;
