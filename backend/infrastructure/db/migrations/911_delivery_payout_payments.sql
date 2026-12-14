-- +goose Up

-- Courier payments (domain/deliveries.Payout) are now created to pay
-- (status open) and marked paid later with the courier's invoice, the day
-- the money went out and proofs of payment. Existing payouts were paid
-- when made: created_at and paid_on come from their paid_at.

ALTER TABLE delivery_payouts DROP CONSTRAINT IF EXISTS delivery_payouts_status_check;
ALTER TABLE delivery_payouts ADD CONSTRAINT delivery_payouts_status_check
    CHECK (status IN ('open', 'paid', 'voided'));

ALTER TABLE delivery_payouts ADD COLUMN created_at TIMESTAMPTZ;
UPDATE delivery_payouts SET created_at = paid_at;
ALTER TABLE delivery_payouts ALTER COLUMN created_at SET DEFAULT now();
ALTER TABLE delivery_payouts ALTER COLUMN created_at SET NOT NULL;

-- paid_at: when it was marked paid; paid_on: the calendar day paid.
ALTER TABLE delivery_payouts ALTER COLUMN paid_at DROP NOT NULL;
ALTER TABLE delivery_payouts ADD COLUMN paid_on DATE;
UPDATE delivery_payouts SET paid_on = paid_at::date;

CREATE INDEX idx_delivery_payouts_courier_created
    ON delivery_payouts (tenant_id, courier_id, created_at DESC, id);

-- The delivery as shown on the payment, frozen like its amount.
ALTER TABLE delivery_payout_lines ADD COLUMN shipping_method_title TEXT NOT NULL DEFAULT '';
ALTER TABLE delivery_payout_lines ADD COLUMN recipient_name TEXT NOT NULL DEFAULT '';
ALTER TABLE delivery_payout_lines ADD COLUMN recipient_city TEXT NOT NULL DEFAULT '';
UPDATE delivery_payout_lines l
   SET shipping_method_title = a.shipping_method_title,
       recipient_name = a.recipient_name,
       recipient_city = a.recipient_city
  FROM delivery_assignments a
 WHERE a.tenant_id = l.tenant_id AND a.sales_order_id = l.sales_order_id;

-- Proofs of payment kept with a payment (bank transfer receipt, photo of a
-- signed receipt); url points at the file store.
CREATE TABLE delivery_payout_files (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID        NOT NULL,
    payout_id    UUID        NOT NULL REFERENCES delivery_payouts(id) ON DELETE CASCADE,
    file_name    TEXT        NOT NULL,
    content_type TEXT        NOT NULL,
    size_bytes   BIGINT      NOT NULL,
    url          TEXT        NOT NULL,
    uploaded_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_delivery_payout_files_payout ON delivery_payout_files (tenant_id, payout_id);

ALTER TABLE delivery_payout_files ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_payout_files FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delivery_payout_files
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE delivery_payout_files;
ALTER TABLE delivery_payout_lines DROP COLUMN recipient_city;
ALTER TABLE delivery_payout_lines DROP COLUMN recipient_name;
ALTER TABLE delivery_payout_lines DROP COLUMN shipping_method_title;
DROP INDEX IF EXISTS idx_delivery_payouts_courier_created;
-- A payment still to pay has no paid_at: it is voided (and its deliveries
-- freed) so the old NOT NULL and status check hold again.
UPDATE delivery_payout_lines SET voided = TRUE
 WHERE payout_id IN (SELECT id FROM delivery_payouts WHERE status = 'open');
UPDATE delivery_payouts SET status = 'voided', voided_at = now() WHERE status = 'open';
UPDATE delivery_payouts SET paid_at = created_at WHERE paid_at IS NULL;
ALTER TABLE delivery_payouts ALTER COLUMN paid_at SET NOT NULL;
ALTER TABLE delivery_payouts DROP COLUMN paid_on;
ALTER TABLE delivery_payouts DROP COLUMN created_at;
ALTER TABLE delivery_payouts DROP CONSTRAINT IF EXISTS delivery_payouts_status_check;
ALTER TABLE delivery_payouts ADD CONSTRAINT delivery_payouts_status_check
    CHECK (status IN ('paid', 'voided'));
