package oms

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// OrderChangeReasonHeaderUpdated is data.reason of oms.sales_order.updated
// when UpdateSalesOrderUseCase changed header fields.
const OrderChangeReasonHeaderUpdated = "header_updated"

const changeDateLayout = "2006-01-02"

// salesOrderHeaderChanges is what UpdateSalesOrderUseCase changed on the
// order's header, before and after; the booked delivery has its own event
// (localDeliveryChanges), and so has the status
// (oms.sales_order.status_changed), so it is not listed twice. Addresses are compared column by column, so only
// the parts that changed are listed.
func salesOrderHeaderChanges(before, after omsDomain.SalesOrder) eventrecord.Changes {
	c := eventrecord.NewChanges().
		Set("number", before.Number, after.Number).
		Set("customer_id", before.CustomerID, after.CustomerID).
		Set("customer_note", before.CustomerNote, after.CustomerNote).
		Set("payment_method", before.PaymentMethod, after.PaymentMethod).
		Set("payment_method_title", before.PaymentMethodTitle, after.PaymentMethodTitle).
		Set("shipping_method", before.ShippingMethod, after.ShippingMethod).
		Set("shipping_method_title", before.ShippingMethodTitle, after.ShippingMethodTitle).
		Set("transaction_id", before.TransactionID, after.TransactionID).
		Set("payment_provider", before.PaymentProvider, after.PaymentProvider).
		Set("payment_external_id", before.PaymentExternalID, after.PaymentExternalID).
		Set("date_paid", before.DatePaid, after.DatePaid).
		Set("date_completed", before.DateCompleted, after.DateCompleted).
		Set("fulfilled", before.Fulfilled, after.Fulfilled)
	setColumnChanges(c, setBillingFields, before.Billing, after.Billing)
	setColumnChanges(c, setShippingFields, before.Shipping, after.Shipping)
	return c
}

// setColumnChanges adds an address's changed columns, named as written by
// set (setBillingFields / setShippingFields).
func setColumnChanges(c eventrecord.Changes, set func(map[string]any, omsDomain.Address), before, after omsDomain.Address) {
	b, a := map[string]any{}, map[string]any{}
	set(b, before)
	set(a, after)
	for column, v := range a {
		c.Set(column, b[column], v)
	}
}

// localDeliveryChanges is how the booked own delivery moved: its day, time
// range, presence confirmation and the ship-by day it sets. Nil when none.
func localDeliveryChanges(before, after omsDomain.SalesOrder) eventrecord.Changes {
	bDate, bSlot, bPresence := deliveryParts(before.LocalDelivery)
	aDate, aSlot, aPresence := deliveryParts(after.LocalDelivery)
	return eventrecord.NewChanges().
		Set("delivery_date", bDate, aDate).
		Set("delivery_slot", bSlot, aSlot).
		Set("delivery_presence_confirmed_at", bPresence, aPresence).
		Set("ship_by_date", changeDate(before.ShipByDate), changeDate(after.ShipByDate))
}

func deliveryParts(d *omsDomain.LocalDelivery) (date, slot any, presence *time.Time) {
	if d == nil {
		return nil, nil, nil
	}
	if !d.Slot.IsZero() {
		slot = d.Slot.String()
	}
	return d.Date.Format(changeDateLayout), slot, d.PresenceConfirmedAt
}

func changeDate(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format(changeDateLayout)
}

// recordLanguageChanged records a change of the order's language, with its
// customer, who may follow it (#386); nothing when it did not change.
func recordLanguageChanged(ctx context.Context, outbox eventrecord.Enqueuer, before, after omsDomain.SalesOrder) error {
	if before.Language == after.Language {
		return nil
	}
	customerID := ""
	if after.CustomerID != nil {
		customerID = *after.CustomerID
	}
	return eventrecord.Record(ctx, outbox, events.SalesOrderLanguageChanged, after.ID,
		eventrecord.NewChanges().Set("language", string(before.Language), string(after.Language)),
		eventrecord.Data{"customer_id": customerID, "language": string(after.Language)})
}
