-- +goose Up

-- A ledger account that is used can no longer be deleted, only archived:
-- kept for its history and reports, no longer offered for new bookings.
ALTER TABLE ledger_accounts ADD COLUMN archived_at TIMESTAMPTZ;

-- Whether an account is used is asked per account, so every column that
-- refers to one gets an index led by that column (the tenant policy's OR
-- keeps a tenant-led index from serving the lookup). Not partial: the
-- lookup is correlated, and a partial index cannot serve a join clause.
CREATE INDEX journal_lines_ledger_account_idx ON journal_lines (ledger_account_id);
CREATE INDEX sales_order_line_items_ledger_account_idx ON sales_order_line_items (ledger_account_id);
CREATE INDEX quote_lines_ledger_account_idx ON quote_lines (ledger_account_id);
CREATE INDEX invoice_lines_ledger_account_idx ON invoice_lines (ledger_account_id);
CREATE INDEX recurring_invoice_lines_ledger_account_idx ON recurring_invoice_lines (ledger_account_id);
CREATE INDEX incoming_document_lines_ledger_account_idx ON incoming_document_lines (ledger_account_id);
CREATE INDEX supplier_memories_ledger_account_idx ON supplier_memories (ledger_account_id);
CREATE INDEX bank_rules_ledger_account_idx ON bank_rules (ledger_account_id);
CREATE INDEX bank_allocations_ledger_account_idx ON bank_allocations (ledger_account_id);
CREATE INDEX financial_accounts_ledger_account_idx ON financial_accounts (ledger_account_id);
CREATE INDEX suppliers_default_ledger_account_idx ON suppliers (default_ledger_account_id);
CREATE INDEX fixed_assets_asset_account_idx ON fixed_assets (asset_account_id);
CREATE INDEX fixed_assets_depreciation_account_idx ON fixed_assets (depreciation_account_id);
CREATE INDEX fixed_assets_expense_account_idx ON fixed_assets (expense_account_id);
CREATE INDEX fixed_assets_proceeds_account_idx ON fixed_assets (proceeds_account_id);

-- +goose Down
DROP INDEX fixed_assets_proceeds_account_idx;
DROP INDEX fixed_assets_expense_account_idx;
DROP INDEX fixed_assets_depreciation_account_idx;
DROP INDEX fixed_assets_asset_account_idx;
DROP INDEX suppliers_default_ledger_account_idx;
DROP INDEX financial_accounts_ledger_account_idx;
DROP INDEX bank_allocations_ledger_account_idx;
DROP INDEX bank_rules_ledger_account_idx;
DROP INDEX supplier_memories_ledger_account_idx;
DROP INDEX incoming_document_lines_ledger_account_idx;
DROP INDEX recurring_invoice_lines_ledger_account_idx;
DROP INDEX invoice_lines_ledger_account_idx;
DROP INDEX quote_lines_ledger_account_idx;
DROP INDEX sales_order_line_items_ledger_account_idx;
DROP INDEX journal_lines_ledger_account_idx;
ALTER TABLE ledger_accounts DROP COLUMN archived_at;
