-- +goose Up

-- A purchase order can arrive in several deliveries (one finished scanner
-- booking each) and be invoiced per delivery. A receipt now records the
-- delivery it came in with, and a purchase order's invoice may name the
-- delivery it is for, so the books clear goods received against that
-- delivery alone instead of the whole order.
ALTER TABLE stock_movements ADD COLUMN booking_id UUID REFERENCES bookings (id) ON DELETE SET NULL;
CREATE INDEX stock_movements_booking_idx ON stock_movements (booking_id) WHERE booking_id IS NOT NULL;

ALTER TABLE incoming_documents ADD COLUMN booking_id UUID REFERENCES bookings (id) ON DELETE SET NULL;
CREATE INDEX incoming_documents_booking_idx ON incoming_documents (booking_id) WHERE booking_id IS NOT NULL;

-- An invoice's delivery is one of its own purchase order's.
-- +goose StatementBegin
CREATE FUNCTION incoming_delivery_of_its_order() RETURNS trigger AS $$
BEGIN
    IF NEW.booking_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM receiving_records r JOIN bookings b ON b.purchase_order_id = r.purchase_order_id
        WHERE r.id = NEW.receiving_record_id AND b.id = NEW.booking_id AND b.tenant_id = NEW.tenant_id) THEN
        RAISE EXCEPTION 'INCOMING_UNKNOWN_DELIVERY' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER incoming_documents_delivery BEFORE INSERT OR UPDATE OF booking_id, receiving_record_id ON incoming_documents
    FOR EACH ROW EXECUTE FUNCTION incoming_delivery_of_its_order();

-- Receipts booked by a scanner booking before this carry the booking in
-- their reason ("scanner booking <id>"); only an exact match of one of the
-- shop's own bookings is linked.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

UPDATE stock_movements m SET booking_id = b.id
FROM bookings b
WHERE m.type = 'receipt' AND m.booking_id IS NULL
  AND b.tenant_id = m.tenant_id
  AND m.reason = 'scanner booking ' || b.id::text;

-- +goose Down
DROP TRIGGER incoming_documents_delivery ON incoming_documents;
DROP FUNCTION incoming_delivery_of_its_order();
DROP INDEX incoming_documents_booking_idx;
ALTER TABLE incoming_documents DROP COLUMN booking_id;
DROP INDEX stock_movements_booking_idx;
ALTER TABLE stock_movements DROP COLUMN booking_id;
