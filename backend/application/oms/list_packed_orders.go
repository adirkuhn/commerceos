package oms

import (
	"context"
	"fmt"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// PackedLabel is the label an order currently has (shipping's newest
// shipment not cancelled).
type PackedLabel struct {
	ShipmentID  string
	Carrier     int
	Barcode     string
	TrackingURL string
}

// packedOrderLabels reads the current label of many orders (the shipping
// module, through its use case); orders without one are left out.
type packedOrderLabels interface {
	LabelsFor(ctx context.Context, salesOrderIDs []string) (map[string]PackedLabel, error)
}

type PackedOrderView struct {
	omsDomain.PackedOrder
	// Label nil: no carrier label (yet, or an own delivery).
	Label *PackedLabel
}

type ListPackedOrdersResult struct {
	// Day is the calendar day listed ("YYYY-MM-DD").
	Day    string
	Orders []PackedOrderView
	Total  int64
}

// ListPackedOrdersUseCase is the packing page's Packed tab: the orders
// whose packing finished on one day (the tenant's reporting timezone;
// today when none is given), most recently packed first, each with its
// label. Read only.
type ListPackedOrdersUseCase struct {
	db       *gorm.DB
	orders   omsDomain.PackedOrderLister
	settings tenantSettingsReader
	labels   packedOrderLabels
	Now      func() time.Time
}

func NewListPackedOrdersUseCase(db *gorm.DB, orders omsDomain.PackedOrderLister, settings tenantSettingsReader, labels packedOrderLabels) *ListPackedOrdersUseCase {
	return &ListPackedOrdersUseCase{db: db, orders: orders, settings: settings, labels: labels, Now: time.Now}
}

func (uc *ListPackedOrdersUseCase) Execute(ctx context.Context, day string, page, perPage int) (*ListPackedOrdersResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = defaultSalesOrdersPerPage
	}
	if perPage > maxSalesOrdersPerPage {
		perPage = maxSalesOrdersPerPage
	}
	result := &ListPackedOrdersResult{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		settings, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		loc := settings.ReportingLocation()
		date := settings.Today(uc.Now())
		if day != "" {
			if date, err = time.Parse(time.DateOnly, day); err != nil {
				return omsDomain.ErrPackedDayInvalid
			}
		}
		from := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
		packed, total, err := uc.orders.ListPacked(ctx, from, from.AddDate(0, 0, 1), perPage, (page-1)*perPage)
		if err != nil {
			return err
		}
		result.Day, result.Total = date.Format(time.DateOnly), total
		result.Orders = make([]PackedOrderView, len(packed))
		for i, p := range packed {
			result.Orders[i] = PackedOrderView{PackedOrder: p}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listPackedOrders: %w", err)
	}
	if len(result.Orders) == 0 || uc.labels == nil {
		return result, nil
	}
	ids := make([]string, len(result.Orders))
	for i, o := range result.Orders {
		ids[i] = o.Order.ID
	}
	labels, err := uc.labels.LabelsFor(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("listPackedOrders: labels: %w", err)
	}
	for i := range result.Orders {
		if l, ok := labels[result.Orders[i].Order.ID]; ok {
			result.Orders[i].Label = &l
		}
	}
	return result, nil
}
