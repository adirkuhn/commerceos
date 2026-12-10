package deliveries

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// AssignmentsUseCase gives orders to couriers -- any order, any shipping
// method -- and keeps each delivery's day and km. Every role may assign
// (it's warehouse work); a paid delivery can't change until its payout is
// voided.
type AssignmentsUseCase struct {
	db          *gorm.DB
	orders      orderReader
	couriers    deliveriesDomain.CourierRepository
	assignments deliveriesDomain.AssignmentRepository
	payouts     deliveriesDomain.PayoutRepository
	outbox      eventrecord.Enqueuer
	now         func() time.Time
}

func NewAssignmentsUseCase(db *gorm.DB, orders orderReader, couriers deliveriesDomain.CourierRepository, assignments deliveriesDomain.AssignmentRepository, payouts deliveriesDomain.PayoutRepository, outbox eventrecord.Enqueuer, now func() time.Time) *AssignmentsUseCase {
	return &AssignmentsUseCase{db: db, orders: orders, couriers: couriers, assignments: assignments, payouts: payouts, outbox: outbox, now: now}
}

// AssignInput gives SalesOrderIDs to CourierID. DeliveryDate (a calendar
// day) applies to every order; nil keeps each order's booked delivery
// day, else the day it already had, else today.
type AssignInput struct {
	SalesOrderIDs []string
	CourierID     string
	DeliveryDate  *time.Time
}

// SkippedOrder is an order left as it was, and why.
type SkippedOrder struct {
	SalesOrderID string
	Err          error
}

type AssignResult struct {
	Assigned []deliveriesDomain.Assignment
	Skipped  []SkippedOrder
}

func (uc *AssignmentsUseCase) Assign(ctx context.Context, in AssignInput) (*AssignResult, error) {
	result := &AssignResult{}
	orders := map[string]omsDomain.SalesOrder{}
	for _, id := range dedupe(in.SalesOrderIDs) {
		o, err := uc.orders.Execute(ctx, id)
		if errors.Is(err, omsDomain.ErrSalesOrderNotFound) {
			result.Skipped = append(result.Skipped, SkippedOrder{SalesOrderID: id, Err: omsDomain.ErrSalesOrderNotFound})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("assignDeliveries: %w", err)
		}
		orders[id] = o.SalesOrder
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		courier, err := uc.couriers.Get(ctx, in.CourierID)
		if err != nil {
			return err
		}
		if !courier.Active {
			return deliveriesDomain.ErrAssignmentCourierArchived
		}
		ids := mapKeys(orders, in.SalesOrderIDs)
		paid, err := uc.payouts.PaidBy(ctx, ids)
		if err != nil {
			return err
		}
		existing, err := uc.existing(ctx, ids)
		if err != nil {
			return err
		}
		now := uc.now()
		for _, id := range ids {
			if paid[id] != "" {
				result.Skipped = append(result.Skipped, SkippedOrder{SalesOrderID: id, Err: deliveriesDomain.ErrAssignmentPaid})
				continue
			}
			before, had := existing[id]
			a := newAssignment(orders[id], courier.ID, uc.deliveryDate(in.DeliveryDate, orders[id], before, had, now), now)
			if had {
				a.DistanceMeters = before.DistanceMeters
			}
			if err := uc.assignments.Upsert(ctx, &a); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, uc.outbox, events.DeliveryAssigned, id, eventrecord.NewChanges().
				Set("courier_id", before.CourierID, a.CourierID).
				Set("delivery_date", dateText(before.DeliveryDate), dateText(a.DeliveryDate))); err != nil {
				return err
			}
			result.Assigned = append(result.Assigned, a)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("assignDeliveries: %w", err)
	}
	return result, nil
}

// Unassign takes orders off their courier; paid or unassigned ones are
// skipped.
func (uc *AssignmentsUseCase) Unassign(ctx context.Context, salesOrderIDs []string) ([]SkippedOrder, error) {
	var skipped []SkippedOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		ids := dedupe(salesOrderIDs)
		paid, err := uc.payouts.PaidBy(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if paid[id] != "" {
				skipped = append(skipped, SkippedOrder{SalesOrderID: id, Err: deliveriesDomain.ErrAssignmentPaid})
				continue
			}
			err := uc.assignments.Delete(ctx, id)
			if errors.Is(err, deliveriesDomain.ErrAssignmentNotFound) {
				skipped = append(skipped, SkippedOrder{SalesOrderID: id, Err: err})
				continue
			}
			if err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, uc.outbox, events.DeliveryUnassigned, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("unassignDeliveries: %w", err)
	}
	return skipped, nil
}

// UpdateAssignmentInput changes an assigned delivery: its day (nil keeps
// it) and its km in meters (ClearDistance unsets it).
type UpdateAssignmentInput struct {
	DeliveryDate   *time.Time
	DistanceMeters *int
	ClearDistance  bool
}

func (uc *AssignmentsUseCase) Update(ctx context.Context, salesOrderID string, in UpdateAssignmentInput) (*deliveriesDomain.Assignment, error) {
	var a *deliveriesDomain.Assignment
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		a, err = uc.assignments.Get(ctx, salesOrderID)
		if err != nil {
			return err
		}
		paid, err := uc.payouts.PaidBy(ctx, []string{salesOrderID})
		if err != nil {
			return err
		}
		if paid[salesOrderID] != "" {
			return deliveriesDomain.ErrAssignmentPaid
		}
		before := *a
		if in.DeliveryDate != nil {
			a.DeliveryDate = calendarDay(*in.DeliveryDate)
		}
		switch {
		case in.ClearDistance:
			err = a.SetDistance(nil)
		case in.DistanceMeters != nil:
			err = a.SetDistance(in.DistanceMeters)
		}
		if err != nil {
			return err
		}
		a.UpdatedAt = uc.now()
		if err := uc.assignments.Upsert(ctx, a); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryAssignmentUpdated, salesOrderID, eventrecord.NewChanges().
			Set("delivery_date", dateText(before.DeliveryDate), dateText(a.DeliveryDate)).
			Set("distance_meters", before.DistanceMeters, a.DistanceMeters))
	})
	if err != nil {
		return nil, fmt.Errorf("updateDeliveryAssignment: %w", err)
	}
	return a, nil
}

// ForOrders is the assignments of the given orders -- which courier has
// each, for the orders list.
func (uc *AssignmentsUseCase) ForOrders(ctx context.Context, salesOrderIDs []string) ([]deliveriesDomain.Assignment, error) {
	var out []deliveriesDomain.Assignment
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.assignments.ListForOrders(ctx, dedupe(salesOrderIDs))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listDeliveryAssignments: %w", err)
	}
	return out, nil
}

func (uc *AssignmentsUseCase) existing(ctx context.Context, ids []string) (map[string]deliveriesDomain.Assignment, error) {
	list, err := uc.assignments.ListForOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]deliveriesDomain.Assignment, len(list))
	for _, a := range list {
		out[a.SalesOrderID] = a
	}
	return out, nil
}

func (uc *AssignmentsUseCase) deliveryDate(chosen *time.Time, o omsDomain.SalesOrder, before deliveriesDomain.Assignment, had bool, now time.Time) time.Time {
	switch {
	case chosen != nil:
		return calendarDay(*chosen)
	case o.LocalDelivery != nil:
		return calendarDay(o.LocalDelivery.Date)
	case had:
		return before.DeliveryDate
	default:
		return calendarDay(now)
	}
}

func newAssignment(o omsDomain.SalesOrder, courierID string, day, now time.Time) deliveriesDomain.Assignment {
	ship := o.Shipping
	if ship.Address1 == "" && ship.City == "" {
		ship = o.Billing
	}
	name := strings.TrimSpace(ship.FirstName + " " + ship.LastName)
	if name == "" {
		name = ship.Company
	}
	return deliveriesDomain.Assignment{
		TenantID: o.TenantID, SalesOrderID: o.ID, CourierID: courierID, DeliveryDate: day,
		OrderNumber: o.DisplayNumber(), ShippingMethod: o.ShippingMethod, ShippingMethodTitle: o.ShippingMethodTitle,
		RecipientName: name, RecipientCity: ship.City, AssignedAt: now, UpdatedAt: now,
	}
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func dateText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

func dedupe(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// mapKeys is the ids present in m, in the order given.
func mapKeys(m map[string]omsDomain.SalesOrder, order []string) []string {
	out := make([]string, 0, len(m))
	for _, id := range dedupe(order) {
		if _, ok := m[id]; ok {
			out = append(out, id)
		}
	}
	return out
}
