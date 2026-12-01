-- +goose Up

-- Every line of a quote, sales order, invoice or recurring invoice may name
-- its category: the revenue account (ledger_accounts of type revenue) it
-- is booked to. NULL books it to the shop's sales account. A product line
-- on a quote may also take another VAT code than its product's; NULL keeps
-- the product's.

-- Lets a line's (tenant_id, ledger_account_id) point here: an account of
-- the same shop.
ALTER TABLE ledger_accounts ADD CONSTRAINT ledger_accounts_tenant_id_key UNIQUE (tenant_id, id);

-- A line's category is one of its shop's revenue accounts.
-- +goose StatementBegin
CREATE FUNCTION line_category_is_revenue() RETURNS trigger AS $$
BEGIN
    IF NEW.ledger_account_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM ledger_accounts a
        WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.ledger_account_id AND a.type = 'revenue') THEN
        RAISE EXCEPTION 'LINE_CATEGORY_NOT_REVENUE' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

ALTER TABLE invoice_lines DROP CONSTRAINT invoice_lines_ledger_account_id_fkey;
ALTER TABLE invoice_lines ADD CONSTRAINT invoice_lines_ledger_account_fkey FOREIGN KEY (tenant_id, ledger_account_id)
    REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT;
CREATE TRIGGER invoice_lines_category BEFORE INSERT OR UPDATE OF ledger_account_id ON invoice_lines
    FOR EACH ROW EXECUTE FUNCTION line_category_is_revenue();

ALTER TABLE recurring_invoice_lines ADD COLUMN ledger_account_id UUID;
ALTER TABLE recurring_invoice_lines ADD CONSTRAINT recurring_invoice_lines_ledger_account_fkey FOREIGN KEY (tenant_id, ledger_account_id)
    REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT;
CREATE TRIGGER recurring_invoice_lines_category BEFORE INSERT OR UPDATE OF ledger_account_id ON recurring_invoice_lines
    FOR EACH ROW EXECUTE FUNCTION line_category_is_revenue();

ALTER TABLE quote_lines ADD COLUMN ledger_account_id UUID;
ALTER TABLE quote_lines ADD CONSTRAINT quote_lines_ledger_account_fkey FOREIGN KEY (tenant_id, ledger_account_id)
    REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT;
CREATE TRIGGER quote_lines_category BEFORE INSERT OR UPDATE OF ledger_account_id ON quote_lines
    FOR EACH ROW EXECUTE FUNCTION line_category_is_revenue();
-- A product line may now take another VAT code than its product's.
ALTER TABLE quote_lines DROP CONSTRAINT quote_lines_product_or_free;
ALTER TABLE quote_lines ADD CONSTRAINT quote_lines_product_or_free CHECK (
    (sku_id IS NOT NULL AND product_id IS NOT NULL)
    OR (sku_id IS NULL AND product_id IS NULL AND btrim(description) <> '' AND vat_code_id IS NOT NULL));

ALTER TABLE sales_order_line_items ADD COLUMN ledger_account_id UUID;
ALTER TABLE sales_order_line_items ADD CONSTRAINT sales_order_line_items_ledger_account_fkey FOREIGN KEY (tenant_id, ledger_account_id)
    REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT;
CREATE TRIGGER sales_order_line_items_category BEFORE INSERT OR UPDATE OF ledger_account_id ON sales_order_line_items
    FOR EACH ROW EXECUTE FUNCTION line_category_is_revenue();

-- +goose Down
SELECT set_config('app.current_tenant', 'bypass_rls', true);
DROP TRIGGER sales_order_line_items_category ON sales_order_line_items;
ALTER TABLE sales_order_line_items DROP COLUMN ledger_account_id;

-- Product lines go back to their product's VAT code.
UPDATE quote_lines SET vat_code_id = NULL WHERE sku_id IS NOT NULL;
ALTER TABLE quote_lines DROP CONSTRAINT quote_lines_product_or_free;
ALTER TABLE quote_lines ADD CONSTRAINT quote_lines_product_or_free CHECK (
    (sku_id IS NOT NULL AND product_id IS NOT NULL AND vat_code_id IS NULL)
    OR (sku_id IS NULL AND product_id IS NULL AND btrim(description) <> '' AND vat_code_id IS NOT NULL));
DROP TRIGGER quote_lines_category ON quote_lines;
ALTER TABLE quote_lines DROP COLUMN ledger_account_id;

DROP TRIGGER recurring_invoice_lines_category ON recurring_invoice_lines;
ALTER TABLE recurring_invoice_lines DROP COLUMN ledger_account_id;

DROP TRIGGER invoice_lines_category ON invoice_lines;
ALTER TABLE invoice_lines DROP CONSTRAINT invoice_lines_ledger_account_fkey;
ALTER TABLE invoice_lines ADD CONSTRAINT invoice_lines_ledger_account_id_fkey FOREIGN KEY (ledger_account_id)
    REFERENCES ledger_accounts (id) ON DELETE RESTRICT;

DROP FUNCTION line_category_is_revenue();
ALTER TABLE ledger_accounts DROP CONSTRAINT ledger_accounts_tenant_id_key;
