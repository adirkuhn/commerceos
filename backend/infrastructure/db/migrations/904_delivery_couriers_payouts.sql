-- +goose Up

-- Couriers (domain/deliveries.Courier): the people or companies paid to
-- deliver the shop's own orders, with a default rate and a rate per
-- shipping method (fixed per delivery, per km, or both; minor units
-- excluding VAT).
CREATE TABLE couriers (
    id                     UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id              UUID        NOT NULL,
    name                   TEXT        NOT NULL,
    kind                   VARCHAR(16) NOT NULL CHECK (kind IN ('person', 'company')),
    email                  TEXT        NOT NULL DEFAULT '',
    phone                  TEXT        NOT NULL DEFAULT '',
    currency_code          CHAR(3)     NOT NULL,
    vat_rate_basis_points  INT         NOT NULL CHECK (vat_rate_basis_points BETWEEN 0 AND 10000),
    default_fixed_minor    BIGINT      NOT NULL DEFAULT 0 CHECK (default_fixed_minor >= 0),
    default_per_km_minor   BIGINT      NOT NULL DEFAULT 0 CHECK (default_per_km_minor >= 0),
    active                 BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_couriers_tenant ON couriers (tenant_id);

CREATE TABLE courier_rates (
    courier_id      UUID   NOT NULL REFERENCES couriers(id) ON DELETE CASCADE,
    tenant_id       UUID   NOT NULL,
    shipping_method TEXT   NOT NULL,
    fixed_minor     BIGINT NOT NULL DEFAULT 0 CHECK (fixed_minor >= 0),
    per_km_minor    BIGINT NOT NULL DEFAULT 0 CHECK (per_km_minor >= 0),
    PRIMARY KEY (courier_id, shipping_method)
);

-- One courier per order: the delivery day it counts for, the km driven
-- (NULL until known), and the order's number, shipping method and
-- recipient copied when assigned.
CREATE TABLE delivery_assignments (
    tenant_id             UUID        NOT NULL,
    sales_order_id        UUID        NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    courier_id            UUID        NOT NULL REFERENCES couriers(id) ON DELETE RESTRICT,
    delivery_date         DATE        NOT NULL,
    distance_meters       INT         CHECK (distance_meters >= 0),
    order_number          TEXT        NOT NULL DEFAULT '',
    shipping_method       TEXT        NOT NULL DEFAULT '',
    shipping_method_title TEXT        NOT NULL DEFAULT '',
    recipient_name        TEXT        NOT NULL DEFAULT '',
    recipient_city        TEXT        NOT NULL DEFAULT '',
    assigned_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, sales_order_id)
);
CREATE INDEX idx_delivery_assignments_courier_day ON delivery_assignments (tenant_id, courier_id, delivery_date);

-- A courier payout: the deliveries paid, their amounts frozen, and the
-- courier's own invoice for the period referenced.
CREATE TABLE delivery_payouts (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             UUID        NOT NULL,
    courier_id            UUID        NOT NULL REFERENCES couriers(id) ON DELETE RESTRICT,
    courier_name          TEXT        NOT NULL,
    currency_code         CHAR(3)     NOT NULL,
    period_from           DATE        NOT NULL,
    period_to             DATE        NOT NULL,
    vat_rate_basis_points INT         NOT NULL,
    subtotal_minor        BIGINT      NOT NULL,
    vat_minor             BIGINT      NOT NULL,
    total_minor           BIGINT      NOT NULL,
    invoice_reference     TEXT        NOT NULL DEFAULT '',
    note                  TEXT        NOT NULL DEFAULT '',
    status                VARCHAR(16) NOT NULL CHECK (status IN ('paid', 'voided')),
    paid_at               TIMESTAMPTZ NOT NULL,
    voided_at             TIMESTAMPTZ
);
CREATE INDEX idx_delivery_payouts_courier ON delivery_payouts (tenant_id, courier_id, paid_at DESC);

-- voided mirrors the payout's status so the unique index below can tell:
-- an order is on at most one payout that isn't voided -- never paid twice.
-- No foreign key to sales_orders: a paid delivery stays on record even if
-- its order is deleted.
CREATE TABLE delivery_payout_lines (
    payout_id       UUID    NOT NULL REFERENCES delivery_payouts(id) ON DELETE CASCADE,
    tenant_id       UUID    NOT NULL,
    sales_order_id  UUID    NOT NULL,
    order_number    TEXT    NOT NULL DEFAULT '',
    shipping_method TEXT    NOT NULL DEFAULT '',
    delivery_date   DATE    NOT NULL,
    distance_meters INT,
    fixed_minor     BIGINT  NOT NULL,
    per_km_minor    BIGINT  NOT NULL,
    amount_minor    BIGINT  NOT NULL,
    voided          BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (payout_id, sales_order_id)
);
CREATE UNIQUE INDEX uq_delivery_payout_lines_order_paid
    ON delivery_payout_lines (tenant_id, sales_order_id) WHERE NOT voided;

ALTER TABLE couriers ENABLE ROW LEVEL SECURITY;
ALTER TABLE couriers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON couriers
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE courier_rates ENABLE ROW LEVEL SECURITY;
ALTER TABLE courier_rates FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON courier_rates
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE delivery_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_assignments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_assignments
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE delivery_payouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_payouts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_payouts
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

ALTER TABLE delivery_payout_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_payout_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_payout_lines
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE delivery_payout_lines;
DROP TABLE delivery_payouts;
DROP TABLE delivery_assignments;
DROP TABLE courier_rates;
DROP TABLE couriers;
