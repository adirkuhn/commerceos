-- +goose Up

-- A sales VAT code's revenue account: a sales line without a category of
-- its own books its turnover there (9% sales on the 1b turnover account,
-- 21% on 1a), and on the sales account when the code has none.
ALTER TABLE vat_codes ADD COLUMN revenue_account_id UUID;
ALTER TABLE vat_codes ADD CONSTRAINT vat_codes_revenue_account_fkey
    FOREIGN KEY (tenant_id, revenue_account_id) REFERENCES ledger_accounts (tenant_id, id) ON DELETE RESTRICT;
ALTER TABLE vat_codes ADD CONSTRAINT vat_codes_revenue_account_sales
    CHECK (revenue_account_id IS NULL OR kind = 'sales');
-- Led by the account: is an account in use, and the key's own check.
CREATE INDEX vat_codes_revenue_account_idx ON vat_codes (revenue_account_id) WHERE revenue_account_id IS NOT NULL;
-- The invoices with lines at a code, to post again when its account moves.
CREATE INDEX invoice_lines_vat_code_idx ON invoice_lines (vat_code_id) WHERE vat_code_id IS NOT NULL;

-- Shops whose chart follows RGS: each sales code takes the RGS turnover
-- account of its box (domain/ledger revenueByBox), when the chart has it.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

UPDATE vat_codes v SET revenue_account_id = pick.account_id
FROM (
    SELECT DISTINCT ON (c.id) c.id AS code_id, a.id AS account_id
    FROM vat_codes c
    JOIN (VALUES
        ('1a', 'WOmzNohOlh'), ('1b', 'WOmzNohOlv'), ('1c', 'WOmzNohOlo'), ('1e', 'WOmzNohOlg'),
        ('2a', 'WOmzNohOll'), ('3a', 'WOmzNohOln'), ('3b', 'WOmzNohOli'), ('3c', 'WOmzNohOla')
    ) AS box (box, taxonomy) ON box.box = CASE WHEN c.country IS NOT NULL THEN '3c' ELSE c.boxes ->> 0 END
    JOIN ledger_accounts a ON a.tenant_id = c.tenant_id AND a.taxonomy = box.taxonomy AND a.type = 'revenue'
    WHERE c.kind = 'sales' AND c.revenue_account_id IS NULL
    ORDER BY c.id, a.code
) AS pick
WHERE v.id = pick.code_id;

-- Their issued invoices with lines at those codes post again: the catch-up
-- of changed documents sees one without a check as changed, reverses its
-- entry and posts it on the new accounts.
DELETE FROM posting_checks c
WHERE c.source_type = 'sales_invoice'
  AND EXISTS (SELECT 1 FROM invoice_lines l JOIN vat_codes v ON v.id = l.vat_code_id
              WHERE l.invoice_id = c.source_id AND v.revenue_account_id IS NOT NULL AND l.ledger_account_id IS NULL);

-- +goose Down
DROP INDEX invoice_lines_vat_code_idx;
ALTER TABLE vat_codes DROP COLUMN revenue_account_id;
