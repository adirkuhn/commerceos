package oms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	invoicesDomain "github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type (
	// removalInvoices is application/invoices.Service: the invoice
	// payments an order's payment was recorded as, and deleting one in
	// the caller's transaction (its journal entry is reversed and an
	// invoice that said it was paid asks to be paid again).
	removalInvoices interface {
		PaymentsFromOrderInTx(ctx context.Context, salesOrderID string) (*invoicesDomain.Invoice, []invoicesDomain.Payment, error)
		OrderOfPaymentInTx(ctx context.Context, paymentID string) (string, error)
		DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error
	}
	removalOrigins interface {
		Of(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error)
	}
	// removalLocks is the books' lock: filed VAT periods, closed years,
	// the books' start.
	removalLocks interface {
		Lock(ctx context.Context) (periods.Lock, error)
	}
)

// PaymentRemovalDeps is what removing an order's payment needs.
type PaymentRemovalDeps struct {
	DB         *gorm.DB
	Orders     omsDomain.SalesOrderRepository
	Parts      omsDomain.SalesOrderPaymentRepository
	Origins    removalOrigins
	Invoices   removalInvoices
	Activities activityLog
	Locks      removalLocks
	Shop       shopday.Settings
	Outbox     eventrecord.Enqueuer
}

// SalesOrderPaymentRemovalUseCase removes an order's payment, the reverse
// of marking it paid (#282), from either side: "Remove payment" on the
// order, or deleting the invoice payment the order's payment was recorded
// as (SettleFromOrder). Both take the same steps in one transaction, so
// the order and its invoice stay in step: the order loses its paid date
// and the parts that paid it and waits for its payment again
// (SalesOrder.WithoutPayment), and the invoice payments recorded from it
// are deleted (application/invoices DeletePaymentInTx).
type SalesOrderPaymentRemovalUseCase struct {
	d   PaymentRemovalDeps
	now func() time.Time
}

func NewSalesOrderPaymentRemovalUseCase(d PaymentRemovalDeps) *SalesOrderPaymentRemovalUseCase {
	return &SalesOrderPaymentRemovalUseCase{d: d, now: time.Now}
}

// PaymentRemovalCheck says whether an order's payment can be removed and
// what would go with it.
type PaymentRemovalCheck struct {
	// Refusal is why not (an omsDomain.ErrPaymentRemoval* error); nil
	// when it can.
	Refusal error
	// Invoice is the order's invoice whose payments would go with it; nil
	// when none would.
	Invoice *invoicesDomain.Invoice
	// InvoicePaymentIDs are those payments.
	InvoicePaymentIDs []string
}

// Payment removal sources: where the shop removed it.
const (
	PaymentRemovedOnOrder   = "order"
	PaymentRemovedOnInvoice = "invoice"
)

// Check is whether the order's payment can be removed now: what the order
// page shows before it offers the action.
func (uc *SalesOrderPaymentRemovalUseCase) Check(ctx context.Context, salesOrderID string) (*PaymentRemovalCheck, error) {
	var out PaymentRemovalCheck
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		order, inv, pays, err := uc.load(ctx, salesOrderID)
		if err != nil {
			return err
		}
		facts, err := uc.facts(ctx, *order, inv, pays, PaymentRemovedOnOrder)
		if err != nil {
			return err
		}
		out.Refusal = order.CanRemovePayment(facts)
		if len(pays) > 0 {
			out.Invoice = inv
			for _, p := range pays {
				out.InvoicePaymentIDs = append(out.InvoicePaymentIDs, p.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("checkSalesOrderPaymentRemoval: %w", err)
	}
	return &out, nil
}

// RemoveFromOrder is "Remove payment" on the order: it returns the order
// without its payment.
func (uc *SalesOrderPaymentRemovalUseCase) RemoveFromOrder(ctx context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error) {
	var out omsDomain.SalesOrder
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		order, inv, pays, err := uc.load(ctx, salesOrderID)
		if err != nil {
			return err
		}
		facts, err := uc.facts(ctx, *order, inv, pays, PaymentRemovedOnOrder)
		if err != nil {
			return err
		}
		if err := order.CanRemovePayment(facts); err != nil {
			return err
		}
		out, err = uc.remove(ctx, *order, inv, pays, PaymentRemovedOnOrder, userID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("removeSalesOrderPayment: %w", err)
	}
	return &out, nil
}

// RemoveFromInvoice deletes a payment on an invoice: one recorded from
// its order's payment takes the order's payment along, under the same
// rules as RemoveFromOrder; any other is deleted as it is. An order that
// is not paid any more only loses the invoice payment.
func (uc *SalesOrderPaymentRemovalUseCase) RemoveFromInvoice(ctx context.Context, invoiceID, paymentID, userID string) error {
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		orderID, err := uc.d.Invoices.OrderOfPaymentInTx(ctx, paymentID)
		if err != nil {
			return err
		}
		if orderID == "" {
			return uc.d.Invoices.DeletePaymentInTx(ctx, invoiceID, paymentID)
		}
		order, inv, pays, err := uc.load(ctx, orderID)
		if errors.Is(err, omsDomain.ErrSalesOrderNotFound) {
			return uc.d.Invoices.DeletePaymentInTx(ctx, invoiceID, paymentID)
		}
		if err != nil {
			return err
		}
		if inv == nil || inv.ID != invoiceID || !hasPayment(pays, paymentID) {
			return uc.d.Invoices.DeletePaymentInTx(ctx, invoiceID, paymentID)
		}
		facts, err := uc.facts(ctx, *order, inv, pays, PaymentRemovedOnInvoice)
		if err != nil {
			return err
		}
		switch err := order.CanRemovePayment(facts); {
		case errors.Is(err, omsDomain.ErrPaymentRemovalNotPaid):
			return uc.d.Invoices.DeletePaymentInTx(ctx, invoiceID, paymentID)
		case err != nil:
			return err
		}
		_, err = uc.remove(ctx, *order, inv, pays, PaymentRemovedOnInvoice, userID)
		return err
	})
	if err != nil {
		return fmt.Errorf("removeInvoicePayment: %w", err)
	}
	return nil
}

func hasPayment(pays []invoicesDomain.Payment, id string) bool {
	for _, p := range pays {
		if p.ID == id {
			return true
		}
	}
	return false
}

// load locks the order's row and then its invoice's
// (PaymentsFromOrderInTx: the order first, as every change of both does)
// and is the order, its invoice and the payments on it recorded from the
// order's payment, read after the locks.
func (uc *SalesOrderPaymentRemovalUseCase) load(ctx context.Context, salesOrderID string) (*omsDomain.SalesOrder, *invoicesDomain.Invoice, []invoicesDomain.Payment, error) {
	inv, pays, err := uc.d.Invoices.PaymentsFromOrderInTx(ctx, salesOrderID)
	if err != nil {
		return nil, nil, nil, err
	}
	order, err := uc.d.Orders.FindByID(ctx, salesOrderID)
	if err != nil {
		return nil, nil, nil, err
	}
	return order, inv, pays, nil
}

// facts reads what CanRemovePayment needs beyond the order. On the
// invoice the shop deletes the invoice's payment itself, so an order its
// invoice paid is no reason to refuse there.
func (uc *SalesOrderPaymentRemovalUseCase) facts(ctx context.Context, order omsDomain.SalesOrder, inv *invoicesDomain.Invoice, pays []invoicesDomain.Payment, source string) (omsDomain.PaymentRemovalFacts, error) {
	var f omsDomain.PaymentRemovalFacts
	origin, err := uc.d.Origins.Of(ctx, order.ID)
	switch {
	case err == nil:
		f.ChannelOwnsPayment = origin.Origin.OwnsPaymentStatus()
	case !errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound):
		return f, err
	}
	if source == PaymentRemovedOnOrder && inv != nil {
		log, err := uc.d.Activities.ListBySalesOrder(ctx, order.ID)
		if err != nil {
			return f, err
		}
		f.PaidByInvoice = omsDomain.LastPaidByInvoice(log, inv.ID)
	}
	var dates []time.Time
	for _, p := range pays {
		if p.BankTransactionID != nil {
			f.Banked = true
		}
		dates = append(dates, p.PaidOn)
	}
	if order.DatePaid != nil {
		day, err := shopday.Today(ctx, uc.d.Shop, *order.DatePaid)
		if err != nil {
			return f, err
		}
		dates = append(dates, day)
	}
	if uc.d.Locks != nil && len(dates) > 0 {
		lock, err := uc.d.Locks.Lock(ctx)
		if err != nil {
			return f, err
		}
		for _, d := range dates {
			if lock.Locked(d) {
				f.Locked = true
			}
		}
	}
	return f, nil
}

// remove takes the payment off the order and its invoice, in the
// caller's transaction, and records it: the invoice payments' own events,
// the order's status change and update as any status change has them, the
// payment_removed event and an entry in the order's activity log.
func (uc *SalesOrderPaymentRemovalUseCase) remove(ctx context.Context, order omsDomain.SalesOrder, inv *invoicesDomain.Invoice, pays []invoicesDomain.Payment, source, userID string) (omsDomain.SalesOrder, error) {
	ids := make([]string, 0, len(pays))
	for _, p := range pays {
		if err := uc.d.Invoices.DeletePaymentInTx(ctx, p.InvoiceID, p.ID); err != nil {
			return omsDomain.SalesOrder{}, err
		}
		ids = append(ids, p.ID)
	}
	parts, err := uc.d.Parts.ListBySalesOrder(ctx, order.ID)
	if err != nil {
		return omsDomain.SalesOrder{}, err
	}
	if err := uc.d.Parts.DeleteBySalesOrder(ctx, order.ID); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	after := order.WithoutPayment()
	// The removal's time is the order's updated_at as stored (microseconds)
	// and in the activity, so marking it paid again can tell nothing
	// changed since (SalesOrder.StatusWhenPaid).
	removedAt := uc.now().UTC().Truncate(time.Microsecond)
	if err := uc.d.Orders.Update(ctx, order.ID, map[string]any{
		"date_paid": nil, "status": string(after.Status), "updated_at": removedAt,
	}); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	if after.Status != order.Status {
		if err := enqueueSalesOrderStatusChanged(ctx, uc.d.Outbox, order.ID, order.Status, after.Status, ""); err != nil {
			return omsDomain.SalesOrder{}, err
		}
	}
	if err := recordSalesOrderUpdated(ctx, uc.d.Outbox, order.ID, salesOrderHeaderChanges(order, after), OrderChangeReasonHeaderUpdated); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	data := eventrecord.Data{"source": source, "invoice_payment_ids": ids}
	invoiceID, invoiceNumber := "", ""
	if inv != nil && len(ids) > 0 {
		invoiceID, invoiceNumber = inv.ID, inv.Number
		data["invoice_id"] = invoiceID
	}
	changes := eventrecord.NewChanges().
		Set("date_paid", order.DatePaid, after.DatePaid).
		Set("status", string(order.Status), string(after.Status)).
		Set("payment_parts", len(parts), 0)
	if err := eventrecord.Record(ctx, uc.d.Outbox, events.SalesOrderPaymentRemoved, order.ID, changes, data); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	var previous omsDomain.SalesOrderStatus
	if after.Status != order.Status {
		previous = order.Status
	}
	summary := "Payment removed: awaiting payment again"
	if invoiceNumber != "" {
		summary = "Payment removed, with its payment on invoice " + invoiceNumber + ": awaiting payment again"
	}
	activity := omsDomain.SalesOrderActivity{
		TenantID: tenant.IDFromContext(ctx), SalesOrderID: order.ID, UserID: actor(userID),
		ActivityType: omsDomain.ActivityTypePaymentRemoved, Summary: summary,
		Metadata: omsDomain.PaymentRemovedMetadata(invoiceID, invoiceNumber, previous, removedAt),
	}
	if err := uc.d.Activities.Create(ctx, &activity); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	if err := recordActivity(ctx, uc.d.Outbox, activity); err != nil {
		return omsDomain.SalesOrder{}, err
	}
	return after, nil
}

// actor is who the activity log names: the user, else the system.
func actor(userID string) string {
	if userID == "" {
		return omsDomain.SystemUserID
	}
	return userID
}
