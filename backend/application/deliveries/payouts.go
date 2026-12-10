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

// PayoutsUseCase is what couriers are owed and paid. Every role may read
// a statement; owners and admins mark deliveries paid and void payouts.
type PayoutsUseCase struct {
	db          *gorm.DB
	couriers    deliveriesDomain.CourierRepository
	assignments deliveriesDomain.AssignmentRepository
	payouts     deliveriesDomain.PayoutRepository
	outbox      eventrecord.Enqueuer
	now         func() time.Time
}

func NewPayoutsUseCase(db *gorm.DB, couriers deliveriesDomain.CourierRepository, assignments deliveriesDomain.AssignmentRepository, payouts deliveriesDomain.PayoutRepository, outbox eventrecord.Enqueuer, now func() time.Time) *PayoutsUseCase {
	return &PayoutsUseCase{db: db, couriers: couriers, assignments: assignments, payouts: payouts, outbox: outbox, now: now}
}

// Statement is the courier's deliveries with a delivery day in [from, to],
// each priced at the courier's rates, and what is still unpaid.
func (uc *PayoutsUseCase) Statement(ctx context.Context, courierID string, from, to time.Time) (*deliveriesDomain.Statement, error) {
	var s deliveriesDomain.Statement
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		s, err = uc.statement(ctx, courierID, from, to)
		return err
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

// PayInput marks the chosen deliveries of the courier's period paid,
// against the courier's invoice for it.
type PayInput struct {
	CourierID        string
	From, To         time.Time
	SalesOrderIDs    []string
	InvoiceReference string
	Note             string
}

func (uc *PayoutsUseCase) Pay(ctx context.Context, in PayInput) (*deliveriesDomain.Payout, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("payCourier: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.statement(ctx, in.CourierID, in.From, in.To)
		if err != nil {
			return err
		}
		p, err = deliveriesDomain.NewPayout(s, in.SalesOrderIDs, in.InvoiceReference, in.Note, uc.now())
		if err != nil {
			return err
		}
		if err := uc.payouts.Create(ctx, p); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutPaid, p.ID, eventrecord.Data{
			"courier_id": p.CourierID, "deliveries": len(p.Lines), "currency_code": p.CurrencyCode,
			"subtotal_minor": p.Totals.SubtotalMinor, "vat_minor": p.Totals.VATMinor, "total_minor": p.Totals.TotalMinor,
			"invoice_reference": p.InvoiceReference,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("payCourier: %w", err)
	}
	return p, nil
}

func (uc *PayoutsUseCase) List(ctx context.Context, courierID string) ([]deliveriesDomain.Payout, error) {
	var out []deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.payouts.List(ctx, courierID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCourierPayouts: %w", err)
	}
	return out, nil
}

func (uc *PayoutsUseCase) Get(ctx context.Context, id string) (*deliveriesDomain.Payout, error) {
	var out *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.payouts.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getCourierPayout: %w", err)
	}
	return out, nil
}

// Void undoes a payout: its deliveries can be changed and paid again.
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
