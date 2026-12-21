package oms

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/errs"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ListOrdersOffTotalMaxLimit caps one page.
const ListOrdersOffTotalMaxLimit = 100

// ErrInvalidOffTotalCheck: neither total nor vat.
var ErrInvalidOffTotalCheck = errs.New("OFF_TOTAL_CHECK_INVALID", "check must be total or vat")

type ListOrdersOffTotalInput struct {
	// Check is what the orders differ on; "" is their total.
	Check omsDomain.OffTotalCheck
	// Cursor is the previous page's NextCursor; empty starts at the first
	// order.
	Cursor string
	// Limit is the page size, 1 to ListOrdersOffTotalMaxLimit (else 50).
	Limit int
}

type ListOrdersOffTotalResult struct {
	Orders []omsDomain.OrderOffTotal
	// NextCursor is empty on the last page.
	NextCursor string
}

// ListOrdersOffTotalUseCase lists the shop's orders whose lines do not add
// up to them by more than cent rounding -- on their total, or on their VAT
// -- so nobody needs SQL to find them. Orders known to stay off are left
// out (see omsDomain.OffTotalOrderLister).
type ListOrdersOffTotalUseCase struct {
	db     *gorm.DB
	orders omsDomain.OffTotalOrderLister
}

func NewListOrdersOffTotalUseCase(db *gorm.DB, orders omsDomain.OffTotalOrderLister) *ListOrdersOffTotalUseCase {
	return &ListOrdersOffTotalUseCase{db: db, orders: orders}
}

func (uc *ListOrdersOffTotalUseCase) Execute(ctx context.Context, in ListOrdersOffTotalInput) (*ListOrdersOffTotalResult, error) {
	if in.Check == "" {
		in.Check = omsDomain.OffTotalCheckTotal
	}
	if !in.Check.Valid() {
		return nil, ErrInvalidOffTotalCheck
	}
	if in.Cursor != "" {
		if _, err := uuid.Parse(in.Cursor); err != nil {
			return nil, ErrInvalidOrderCursor
		}
	}
	if in.Limit < 1 || in.Limit > ListOrdersOffTotalMaxLimit {
		in.Limit = 50
	}
	var orders []omsDomain.OrderOffTotal
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		// One more than a page says whether another follows.
		orders, err = uc.orders.ListOrdersOffTotal(ctx, in.Check, in.Cursor, orderTolerance, in.Limit+1)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listOrdersOffTotal: %w", err)
	}
	result := &ListOrdersOffTotalResult{Orders: orders}
	if len(orders) > in.Limit {
		result.Orders = orders[:in.Limit]
		result.NextCursor = result.Orders[in.Limit-1].ID
	}
	return result, nil
}
