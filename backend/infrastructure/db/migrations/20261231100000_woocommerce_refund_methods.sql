-- +goose Up

-- Per shop and WooCommerce payment method (the gateway id Woo orders
-- carry, in lower case; '' for orders without one): how a new refund of an
-- order paid with it is paid back (domain/oms woo_refund_methods.go).
-- gateway: the refund_dispatch job asks WooCommerce to refund through the
-- gateway; record: the job records it in WooCommerce only and staff pay
-- the customer; by_hand: nothing is sent. A method without a row is by
-- hand, so this migration changes nothing for any shop. max_order_age_days:
-- an order paid longer ago is paid back by hand (NULL: no limit).
-- recheck_after_hours: read a sent refund again that long after (0: off).
--
-- It replaces the woocommerce row of sales_order_refund_settings, which
-- this release no longer reads and leaves in place, so the previous
-- release still runs on this database (a rollback).
CREATE TABLE woocommerce_refund_methods (
    tenant_id           UUID        NOT NULL,
    payment_method      TEXT        NOT NULL CHECK (payment_method = lower(btrim(payment_method)) AND char_length(payment_method) <= 100),
    mode                TEXT        NOT NULL CHECK (mode IN ('gateway', 'record', 'by_hand')),
    max_order_age_days  INTEGER     CHECK (max_order_age_days BETWEEN 1 AND 3650),
    recheck_after_hours INTEGER     NOT NULL DEFAULT 0 CHECK (recheck_after_hours BETWEEN 0 AND 720),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, payment_method)
);

ALTER TABLE woocommerce_refund_methods ENABLE ROW LEVEL SECURITY;
ALTER TABLE woocommerce_refund_methods FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON woocommerce_refund_methods
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE woocommerce_refund_methods;
