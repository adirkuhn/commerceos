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
	// From, To are the calendar days listed ("YYYY-MM-DD", both included).
	From, To string
	Orders   []PackedOrderView
	Total    int64
}

// ListPackedOrdersInput is the Packed tab's filter. From, To are calendar
// days ("YYYY-MM-DD", both included): From empty is the shop's today, To
// empty is From. View splits regular and frozen like the queues; Search
// matches the order number or customer name.
type ListPackedOrdersInput struct {
	From, To      string
	View          omsDomain.QueueView
	Search        string
	Page, PerPage int
}

// ListPackedOrdersUseCase is the packing page's Packed tab: the orders
// whose packing finished on the days asked (the tenant's reporting
// timezone), most recently packed first, each with its label. Read only.
type ListPackedOrdersUseCase struct {
	db          *gorm.DB
	orders      omsDomain.PackedOrderLister
	settings    tenantSettingsReader
	labels      packedOrderLabels
	ownDelivery ownDeliveryMethods
	Now         func() time.Time
}

func NewListPackedOrdersUseCase(db *gorm.DB, orders omsDomain.PackedOrderLister, settings tenantSettingsReader, labels packedOrderLabels) *ListPackedOrdersUseCase {
	return &ListPackedOrdersUseCase{db: db, orders: orders, settings: settings, labels: labels, Now: time.Now}
}

// WithOwnDelivery adds the own-delivery methods to the frozen view (see
// ListPackingQueueUseCase.WithOwnDelivery).
func (uc *ListPackedOrdersUseCase) WithOwnDelivery(o ownDeliveryMethods) *ListPackedOrdersUseCase {
	uc.ownDelivery = o
	return uc
}

func (uc *ListPackedOrdersUseCase) Execute(ctx context.Context, in ListPackedOrdersInput) (*ListPackedOrdersResult, error) {
	page, perPage := in.Page, in.PerPage
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = defaultSalesOrdersPerPage
	}
	if perPage > maxSalesOrdersPerPage {
		perPage = maxSalesOrdersPerPage
	}
	var frozen *omsDomain.FrozenFilter
	if in.View != omsDomain.QueueViewAll && in.View != "" {
		var own omsDomain.OwnDeliveryMethods
		if uc.ownDelivery != nil {
			var err error
			if own, err = uc.ownDelivery.OwnDeliveryMethods(ctx); err != nil {
				return nil, fmt.Errorf("listPackedOrders: %w", err)
			}
		}
		var f omsDomain.ListSalesOrdersFilter
		in.View.Narrow(&f, own)
		frozen = f.Frozen
	}
	result := &ListPackedOrdersResult{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		settings, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		from, to, err := packedDays(in.From, in.To, settings.Today(uc.Now()))
		if err != nil {
			return err
		}
		loc := settings.ReportingLocation()
		start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
		end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
		packed, total, err := uc.orders.ListPacked(ctx, omsDomain.PackedOrdersFilter{From: start, To: end, Frozen: frozen, Search: in.Search}, perPage, (page-1)*perPage)
		if err != nil {
			return err
		}
		result.From, result.To, result.Total = from.Format(time.DateOnly), to.Format(time.DateOnly), total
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

// packedDays reads the Packed tab's day range: from empty is today, to
// empty is from; to must not come before from.
func packedDays(fromRaw, toRaw string, today time.Time) (from, to time.Time, err error) {
	from = today
	if fromRaw != "" {
		if from, err = time.Parse(time.DateOnly, fromRaw); err != nil {
			return from, to, omsDomain.ErrPackedDayInvalid
		}
	}
	to = from
	if toRaw != "" {
		if to, err = time.Parse(time.DateOnly, toRaw); err != nil {
			return from, to, omsDomain.ErrPackedDayInvalid
		}
	}
	if to.Before(from) {
		return from, to, omsDomain.ErrPackedDayInvalid
	}
	return from, to, nil
}
