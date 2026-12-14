package deliveries

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// DefaultPayoutsPerPage and MaxPayoutsPerPage bound a page of payments.
const (
	DefaultPayoutsPerPage = 20
	MaxPayoutsPerPage     = 100
)

// PayoutsDeps are the ports PayoutsUseCase works through.
type PayoutsDeps struct {
	DB          *gorm.DB
	Couriers    deliveriesDomain.CourierRepository
	Assignments deliveriesDomain.AssignmentRepository
	Payouts     deliveriesDomain.PayoutRepository
	Customers   deliveriesDomain.OrderCustomerReader
	Outbox      eventrecord.Enqueuer
	Now         func() time.Time
}

// PayoutsUseCase is what couriers are owed and paid. Every role may read
// a statement and the payments; owners and admins create payments, mark
// them paid and void them.
type PayoutsUseCase struct {
	db          *gorm.DB
	couriers    deliveriesDomain.CourierRepository
	assignments deliveriesDomain.AssignmentRepository
	payouts     deliveriesDomain.PayoutRepository
	customers   deliveriesDomain.OrderCustomerReader
	outbox      eventrecord.Enqueuer
	now         func() time.Time
}

func NewPayoutsUseCase(d PayoutsDeps) *PayoutsUseCase {
	return &PayoutsUseCase{
		db: d.DB, couriers: d.Couriers, assignments: d.Assignments, payouts: d.Payouts,
		customers: d.Customers, outbox: d.Outbox, now: d.Now,
	}
}

// Statement is the courier's deliveries with a delivery day in [from, to],
// each priced at the courier's rates, and what is still unpaid.
func (uc *PayoutsUseCase) Statement(ctx context.Context, courierID string, from, to time.Time) (*deliveriesDomain.Statement, error) {
	var s deliveriesDomain.Statement
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if s, err = uc.statement(ctx, courierID, from, to); err != nil {
			return err
		}
		ids := make([]string, 0, len(s.Lines))
		for _, l := range s.Lines {
			ids = append(ids, l.SalesOrderID)
		}
		customers, err := uc.customers.CustomerIDs(ctx, ids)
		if err != nil {
			return err
		}
		for i := range s.Lines {
			s.Lines[i].CustomerID = customers[s.Lines[i].SalesOrderID]
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("courierStatement: %w", err)
	}
	return &s, nil
}

func (uc *PayoutsUseCase) statement(ctx context.Context, courierID string, from, to time.Time) (deliveriesDomain.Statement, error) {
	from, to = calendarDay(from), calendarDay(to)
	courier, err := uc.couriers.Get(ctx, courierID)
	if err != nil {
		return deliveriesDomain.Statement{}, err
	}
	list, err := uc.assignments.ListForCourier(ctx, courierID, from, to)
	if err != nil {
		return deliveriesDomain.Statement{}, err
	}
	ids := make([]string, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.SalesOrderID)
	}
	paid, err := uc.payouts.PaidBy(ctx, ids)
	if err != nil {
		return deliveriesDomain.Statement{}, err
	}
	return deliveriesDomain.NewStatement(courier, from, to, list, paid), nil
}

// CreatePayoutInput is a payment to make for the chosen deliveries of the
// courier's period.
type CreatePayoutInput struct {
	CourierID     string
	From, To      time.Time
	SalesOrderIDs []string
	Note          string
}

// Create makes a payment (to pay) for the chosen deliveries; its orders
// are marked Completed from the deliveries.payout.created event.
func (uc *PayoutsUseCase) Create(ctx context.Context, in CreatePayoutInput) (*deliveriesDomain.Payout, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("createCourierPayout: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.statement(ctx, in.CourierID, in.From, in.To)
		if err != nil {
			return err
		}
		if p, err = deliveriesDomain.NewPayout(s, in.SalesOrderIDs, in.Note, uc.now()); err != nil {
			return err
		}
		if err := uc.payouts.Create(ctx, p); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutCreated, p.ID, eventrecord.Data{
			"courier_id": p.CourierID, "sales_order_ids": p.SalesOrderIDs(), "currency_code": p.CurrencyCode,
			"subtotal_minor": p.Totals.SubtotalMinor, "vat_minor": p.Totals.VATMinor, "total_minor": p.Totals.TotalMinor,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("createCourierPayout: %w", err)
	}
	return p, nil
}

// MarkPaid records that an open payment was made.
func (uc *PayoutsUseCase) MarkPaid(ctx context.Context, id string, in deliveriesDomain.MarkPaidInput) (*deliveriesDomain.Payout, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("markCourierPayoutPaid: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if p, err = uc.payouts.Get(ctx, id); err != nil {
			return err
		}
		before := *p
		if err := p.MarkPaid(in, uc.now()); err != nil {
			return err
		}
		if err := uc.payouts.MarkPaid(ctx, p); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutPaid, p.ID, eventrecord.NewChanges().
			Set("status", string(before.Status), string(p.Status)).
			Set("invoice_reference", before.InvoiceReference, p.InvoiceReference).
			Set("paid_on", nil, p.PaidOn.Format(time.DateOnly)).
			Set("note", before.Note, p.Note))
	})
	if err != nil {
		return nil, fmt.Errorf("markCourierPayoutPaid: %w", err)
	}
	return p, nil
}

// PayoutList is one page of a courier's payments and how many there are.
type PayoutList struct {
	Items []deliveriesDomain.Payout
	Total int64
}

// List is page (from 1) of the courier's payments, newest first.
func (uc *PayoutsUseCase) List(ctx context.Context, courierID string, page, perPage int) (*PayoutList, error) {
	if perPage <= 0 {
		perPage = DefaultPayoutsPerPage
	}
	perPage = min(perPage, MaxPayoutsPerPage)
	page = max(page, 1)
	out := &PayoutList{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out.Items, out.Total, err = uc.payouts.List(ctx, courierID, deliveriesDomain.PayoutPage{Limit: perPage, Offset: (page - 1) * perPage})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCourierPayouts: %w", err)
	}
	return out, nil
}

// Get is one payment with its deliveries (each linked to its order's
// customer) and files.
func (uc *PayoutsUseCase) Get(ctx context.Context, id string) (*deliveriesDomain.Payout, error) {
	var out *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if out, err = uc.payouts.Get(ctx, id); err != nil {
			return err
		}
		customers, err := uc.customers.CustomerIDs(ctx, out.SalesOrderIDs())
		if err != nil {
			return err
		}
		for i := range out.Lines {
			out.Lines[i].CustomerID = customers[out.Lines[i].SalesOrderID]
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getCourierPayout: %w", err)
	}
	return out, nil
}

// Void undoes a payment, open or paid: its deliveries can be changed and
// paid again. Its orders stay Completed.
func (uc *PayoutsUseCase) Void(ctx context.Context, id string) (*deliveriesDomain.Payout, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("voidCourierPayout: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		p, err = uc.payouts.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := p.Void(uc.now()); err != nil {
			return err
		}
		if err := uc.payouts.Void(ctx, p); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutVoided, p.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("voidCourierPayout: %w", err)
	}
	return p, nil
}
