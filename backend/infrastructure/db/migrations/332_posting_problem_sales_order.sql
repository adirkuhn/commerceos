-- +goose Up
-- A sales order with a line that got no VAT code is listed among the
-- posting problems (source_type sales_order), so the shop sees it and
-- can try it again once it has the code.
ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day',
    'fixed_asset', 'asset_depreciation', 'asset_disposal', 'sales_order'));

-- +goose Down
DELETE FROM posting_problems WHERE source_type = 'sales_order';
ALTER TABLE posting_problems DROP CONSTRAINT posting_problems_source_type_check;
ALTER TABLE posting_problems ADD CONSTRAINT posting_problems_source_type_check CHECK (source_type IN ('sales_invoice',
    'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day',
    'fixed_asset', 'asset_depreciation', 'asset_disposal'));
