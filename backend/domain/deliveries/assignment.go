package deliveries

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrAssignmentNotFound        = errs.New("DELIVERY_ASSIGNMENT_NOT_FOUND", "the order is not assigned to a courier")
	ErrAssignmentPaid            = errs.New("DELIVERY_ASSIGNMENT_PAID", "the delivery was already paid; void its payout first")
	ErrAssignmentInvalidDistance = errs.New("DELIVERY_ASSIGNMENT_INVALID_DISTANCE", "the distance must be zero or more")
	ErrAssignmentCourierArchived = errs.New("DELIVERY_ASSIGNMENT_COURIER_ARCHIVED", "an archived courier can't be given orders")
)

// Assignment is one order given to a courier to deliver on a day. The
// order's number, shipping method and recipient are copied when it is
// assigned, so the courier's statement reads without the order module.
type Assignment struct {
	TenantID     string
	SalesOrderID string
	CourierID    string
	// DeliveryDate is the calendar day (UTC midnight) the delivery counts
	// for on the courier's statement.
	DeliveryDate time.Time
	// DistanceMeters is the km driven for this delivery, typed in or
	// planned; nil when not known.
	DistanceMeters      *int
	OrderNumber         string
	ShippingMethod      string
	ShippingMethodTitle string
	RecipientName       string
	RecipientCity       string
	AssignedAt          time.Time
	UpdatedAt           time.Time
}

// SetDistance sets the km driven, in meters; nil clears it.
func (a *Assignment) SetDistance(meters *int) error {
	if meters != nil && *meters < 0 {
		return ErrAssignmentInvalidDistance
	}
	a.DistanceMeters = meters
	return nil
}

// AssignmentRepository persists assignments, one per order.
type AssignmentRepository interface {
	Get(ctx context.Context, salesOrderID string) (*Assignment, error)
	Upsert(ctx context.Context, a *Assignment) error
	Delete(ctx context.Context, salesOrderID string) error
	// ListForCourier is the courier's assignments with a delivery day in
	// [from, to], both inclusive.
	ListForCourier(ctx context.Context, courierID string, from, to time.Time) ([]Assignment, error)
	// ListForOrders is the assignments of the given orders (any courier).
	ListForOrders(ctx context.Context, salesOrderIDs []string) ([]Assignment, error)
	CountForCourier(ctx context.Context, courierID string) (int64, error)
}
