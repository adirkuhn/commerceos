package oms

import (
	"context"
	"fmt"
	"strings"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type queueOrderLister interface {
	List(ctx context.Context, filter omsDomain.ListSalesOrdersFilter) ([]omsDomain.SalesOrder, int64, error)
	omsDomain.SalesOrderCounter
	omsDomain.SalesOrderDayCounter
}

type openPickingSessionLister interface {
	ListOpenBySalesOrders(ctx context.Context, salesOrderIDs []string) ([]omsDomain.PickingSession, error)
}

type activePackingSessionLister interface {
	ListActiveBySalesOrders(ctx context.Context, salesOrderIDs []string) ([]omsDomain.PackingSession, error)
}

// ownDeliveryMethods are the shipping methods the shop delivers itself on
// an appointment (the shipping module's mappings) -- with the appointment
// itself they split the queues into regular and frozen.
type ownDeliveryMethods interface {
	OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error)
}

type packSessionScanChecker interface {
	SessionIDsWithScans(ctx context.Context, sessionIDs []string) ([]string, error)
}

// ListQueueResult is one page of the picking or packing queue.
type ListQueueResult struct {
	Entries []omsDomain.QueueEntry
	// Total: every order the page is from (the view, on the frozen view
	// narrowed to Day).
	Total int64
	// Counts: each tab's whole queue, on the regular and frozen views
	// (nil on all).
	Counts *QueueCounts
	// Days: the frozen view's delivery days with their orders (every
	// day, not only Day); nil on the other views.
	Days []omsDomain.DeliveryDayCount
	// Day: the delivery day the frozen view was narrowed to, next
	// resolved; nil on the other views.
	Day *omsDomain.QueueDay
}

// QueueCounts is how many orders each split queue tab holds.
type QueueCounts struct {
	Regular int64
	Frozen  int64
}

// orderQueue lists one page of orders matching a queue filter, each with
// who is working it (see domain/oms.NewQueueEntry). Shared by the picking
// and packing queues -- they differ only in which orders they list.
type orderQueue struct {
	db          *gorm.DB
	orderRepo   queueOrderLister
	pickingRepo openPickingSessionLister
	packingRepo activePackingSessionLister
	packScans   packSessionScanChecker
	ownDelivery ownDeliveryMethods
}

// list: search narrows the listed page (see ListSalesOrdersFilter.Search),
// never the tab or day counts, which always cover the whole queue.
func (q orderQueue) list(ctx context.Context, filter omsDomain.ListSalesOrdersFilter, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay, search string) (*ListQueueResult, error) {
	var own omsDomain.OwnDeliveryMethods
	if view != omsDomain.QueueViewAll && q.ownDelivery != nil {
		var err error
		if own, err = q.ownDelivery.OwnDeliveryMethods(ctx); err != nil {
			return nil, err
		}
	}
	queue := filter
	view.Narrow(&filter, own)
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = defaultSalesOrdersPerPage
	}
	if perPage > maxSalesOrdersPerPage {
		perPage = maxSalesOrdersPerPage
	}
	filter.Limit, filter.Offset = perPage, (page-1)*perPage

	result := &ListQueueResult{}
	err := tenant.WithTenant(ctx, q.db, func(ctx context.Context) error {
		if view != omsDomain.QueueViewAll {
			counts, err := q.tabCounts(ctx, queue, own)
			if err != nil {
				return err
			}
			result.Counts = counts
		}
		if view == omsDomain.QueueViewFrozen {
			days, err := q.orderRepo.CountByDeliveryDay(ctx, filter)
			if err != nil {
				return err
			}
			resolved := day.Resolve(days)
			resolved.Narrow(&filter)
			result.Days, result.Day = days, &resolved
		}
		filter.Search = strings.TrimSpace(search)
		orders, total, err := q.orderRepo.List(ctx, filter)
		if err != nil {
			return err
		}
		result.Total = total
		if len(orders) == 0 {
			return nil
		}

		ids := make([]string, len(orders))
		for i, o := range orders {
			ids[i] = o.ID
		}
		pickings, err := q.pickingRepo.ListOpenBySalesOrders(ctx, ids)
		if err != nil {
			return err
		}
		packings, err := q.packingRepo.ListActiveBySalesOrders(ctx, ids)
		if err != nil {
			return err
		}
		packingIDs := make([]string, len(packings))
		for i, p := range packings {
			packingIDs[i] = p.ID
		}
		withScans, err := q.packScans.SessionIDsWithScans(ctx, packingIDs)
		if err != nil {
			return err
		}
		hasScans := make(map[string]bool, len(withScans))
		for _, id := range withScans {
			hasScans[id] = true
		}

		pickingByOrder := make(map[string]*omsDomain.PickingSession, len(pickings))
		for i := range pickings {
			pickingByOrder[pickings[i].SalesOrderID] = &pickings[i]
		}
		packingByOrder := make(map[string]*omsDomain.PackingSession, len(packings))
		for i := range packings {
			packingByOrder[packings[i].SalesOrderID] = &packings[i]
		}
		now := time.Now()
		result.Entries = make([]omsDomain.QueueEntry, len(orders))
		for i, o := range orders {
			packing := packingByOrder[o.ID]
			result.Entries[i] = omsDomain.NewQueueEntry(o, pickingByOrder[o.ID], packing, packing != nil && hasScans[packing.ID], now)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// tabCounts counts the regular and frozen tabs of queue (the queue's
// own filter, no view applied).
func (q orderQueue) tabCounts(ctx context.Context, queue omsDomain.ListSalesOrdersFilter, own omsDomain.OwnDeliveryMethods) (*QueueCounts, error) {
	regular, frozen := queue, queue
	omsDomain.QueueViewRegular.Narrow(&regular, own)
	omsDomain.QueueViewFrozen.Narrow(&frozen, own)
	var counts QueueCounts
	var err error
	if counts.Regular, err = q.orderRepo.Count(ctx, regular); err != nil {
		return nil, err
	}
	if counts.Frozen, err = q.orderRepo.Count(ctx, frozen); err != nil {
		return nil, err
	}
	return &counts, nil
}

// ListPackingQueueUseCase is the packing screens' order queue: every order
// still to be packed (see ListSalesOrdersFilter.AwaitingPacking), each with
// whoever is actively working it -- the UI shows those read-only to
// everyone else. Read-only.
type ListPackingQueueUseCase struct{ queue orderQueue }

func NewListPackingQueueUseCase(db *gorm.DB, orderRepo queueOrderLister, pickingRepo openPickingSessionLister, packingRepo activePackingSessionLister, packScans packSessionScanChecker) *ListPackingQueueUseCase {
	return &ListPackingQueueUseCase{queue: orderQueue{db: db, orderRepo: orderRepo, pickingRepo: pickingRepo, packingRepo: packingRepo, packScans: packScans}}
}

// WithOwnDelivery adds the own-delivery methods to the frozen view;
// without it only orders with a booked appointment count as frozen.
func (uc *ListPackingQueueUseCase) WithOwnDelivery(o ownDeliveryMethods) *ListPackingQueueUseCase {
	uc.queue.ownDelivery = o
	return uc
}

func (uc *ListPackingQueueUseCase) Execute(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay) (*ListQueueResult, error) {
	result, err := uc.queue.list(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPacking: true}, page, perPage, view, day, "")
	if err != nil {
		return nil, fmt.Errorf("listPackingQueue: %w", err)
	}
	return result, nil
}

// ListPickingQueueUseCase is the picking screens' order queue: every order
// still to be picked (see ListSalesOrdersFilter.AwaitingPicking), each with
// whoever is working it and whether packing has it (InPacking) -- the UI
// shows those as a read-only item list. Read-only.
type ListPickingQueueUseCase struct{ queue orderQueue }

func NewListPickingQueueUseCase(db *gorm.DB, orderRepo queueOrderLister, pickingRepo openPickingSessionLister, packingRepo activePackingSessionLister, packScans packSessionScanChecker) *ListPickingQueueUseCase {
	return &ListPickingQueueUseCase{queue: orderQueue{db: db, orderRepo: orderRepo, pickingRepo: pickingRepo, packingRepo: packingRepo, packScans: packScans}}
}

// WithOwnDelivery: see ListPackingQueueUseCase.WithOwnDelivery.
func (uc *ListPickingQueueUseCase) WithOwnDelivery(o ownDeliveryMethods) *ListPickingQueueUseCase {
	uc.queue.ownDelivery = o
	return uc
}

// Execute: search (may be empty) matches the order number or the billing
// customer's name.
func (uc *ListPickingQueueUseCase) Execute(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay, search string) (*ListQueueResult, error) {
	result, err := uc.queue.list(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPicking: true}, page, perPage, view, day, search)
	if err != nil {
		return nil, fmt.Errorf("listPickingQueue: %w", err)
	}
	return result, nil
}
