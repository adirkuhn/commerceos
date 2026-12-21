package deliveries

import (
	"context"
	"fmt"
	"time"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// dayListPageSize is how many orders one list call reads; a day is read
// page by page until every order is in.
const dayListPageSize = 200

// orderLister is application/oms.ListSalesOrdersUseCase.
type orderLister interface {
	Execute(ctx context.Context, in appoms.ListSalesOrdersInput) (*appoms.ListSalesOrdersResult, error)
}

// orderReader is application/oms.GetSalesOrderUseCase: an order with its
// line items.
type orderReader interface {
	Execute(ctx context.Context, id string) (*appoms.GetSalesOrderResult, error)
}

// productCategorySource is the catalog's product categories: each
// product's category, and the category tree (child -> parent).
type productCategorySource interface {
	ProductCategories(ctx context.Context, productIDs []string) (map[string]string, error)
	CategoryParents(ctx context.Context) (map[string]string, error)
}

// settingsSource is GetSettingsUseCase.
type settingsSource interface {
	Execute(ctx context.Context) (*deliveriesDomain.Settings, error)
}

// ListDayUseCase is one day's own deliveries -- the driver's list, the
// routes and the packing list: every still-deliverable order booked for
// that day or assigned to a courier for it (the assignment's day wins), in
// driving order, with its items and the cold-chain ones marked.
type ListDayUseCase struct {
	orders     orderLister
	reader     orderReader
	categories productCategorySource
	settings   settingsSource
}

func NewListDayUseCase(orders orderLister, reader orderReader, categories productCategorySource, settings settingsSource) *ListDayUseCase {
	return &ListDayUseCase{orders: orders, reader: reader, categories: categories, settings: settings}
}

func (uc *ListDayUseCase) Execute(ctx context.Context, date time.Time) (*deliveriesDomain.Day, error) {
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	orders, err := uc.onRun(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("listDeliveryDay: %w", err)
	}
	coldChain, err := uc.coldChain(ctx)
	if err != nil {
		return nil, fmt.Errorf("listDeliveryDay: %w", err)
	}
	stops := make([]deliveriesDomain.Stop, 0, len(orders))
	lineItems := map[string][]omsDomain.SalesOrderLineItem{}
	var productIDs []string
	for _, o := range orders {
		got, err := uc.reader.Execute(ctx, o.ID)
		if err != nil {
			return nil, fmt.Errorf("listDeliveryDay: order %s: %w", o.ID, err)
		}
		lineItems[o.ID] = got.LineItems
		for _, li := range got.LineItems {
			if li.ProductID != nil {
				productIDs = append(productIDs, *li.ProductID)
			}
		}
	}
	categoryOf, err := uc.categories.ProductCategories(ctx, productIDs)
	if err != nil {
		return nil, fmt.Errorf("listDeliveryDay: %w", err)
	}
	for _, o := range orders {
		stops = append(stops, deliveriesDomain.Stop{Order: o, Lines: stopLines(lineItems[o.ID], categoryOf, coldChain)})
	}
	result := deliveriesDomain.NewDay(day, stops)
	return &result, nil
}

func (uc *ListDayUseCase) onRun(ctx context.Context, day time.Time) ([]omsDomain.SalesOrder, error) {
	var out []omsDomain.SalesOrder
	for page := 1; ; page++ {
		res, err := uc.orders.Execute(ctx, appoms.ListSalesOrdersInput{
			Page: page, PerPage: dayListPageSize,
			DeliveryRun: &omsDomain.DeliveryRunFilter{
				Date: day, Status: deliveriesDomain.DeliverableStatuses(), AssignedStatus: deliveriesDomain.AssignedDeliverableStatuses(),
			},
		})
		if err != nil {
			return nil, err
		}
		out = append(out, res.SalesOrders...)
		if len(res.SalesOrders) < dayListPageSize || int64(len(out)) >= res.Total {
			return out, nil
		}
	}
}

func (uc *ListDayUseCase) coldChain(ctx context.Context) (deliveriesDomain.ColdChain, error) {
	settings, err := uc.settings.Execute(ctx)
	if err != nil {
		return deliveriesDomain.ColdChain{}, err
	}
	parents, err := uc.categories.CategoryParents(ctx)
	if err != nil {
		return deliveriesDomain.ColdChain{}, err
	}
	return deliveriesDomain.NewColdChain(settings, parents), nil
}

func stopLines(items []omsDomain.SalesOrderLineItem, categoryOf map[string]string, coldChain deliveriesDomain.ColdChain) []deliveriesDomain.StopLine {
	out := make([]deliveriesDomain.StopLine, 0, len(items))
	for _, li := range items {
		line := deliveriesDomain.StopLine{Name: li.Name, SKUID: li.SKUID, SKUCode: li.SKUCode, Quantity: li.Quantity}
		if li.ProductID != nil {
			line.ColdChain = coldChain.Includes(categoryOf[*li.ProductID])
		}
		out = append(out, line)
	}
	return out
}
