-- +goose Up

-- The layout a sales order's confirmation prints in, the shop's own; NULL
-- is the shop's default (see 267 for invoices and quotes).
ALTER TABLE sales_orders ADD COLUMN layout_id UUID;
ALTER TABLE sales_orders ADD CONSTRAINT sales_orders_layout_fkey FOREIGN KEY (tenant_id, layout_id)
    REFERENCES document_layouts (tenant_id, id) ON DELETE SET NULL (layout_id);

-- +goose Down
ALTER TABLE sales_orders DROP COLUMN layout_id;
