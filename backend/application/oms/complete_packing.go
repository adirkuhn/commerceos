package oms

import (
	"context"
	"fmt"
	"github.com/adirkuhn/commerceos/domain/locale"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// MissingPackItem mirrors MissingPickItem -- one order line item that
// wasn't fully packed by the time the session was finished.
type MissingPackItem struct {
	LineItemID  string
	Name        string
	ExpectedQty int64
	PackedQty   int64
}

// CompletePackingResult: Completed false with StockShortfalls set means
// nothing was applied or completed yet -- staff must decide each shortfall
// (Resolutions) and finish again, same as picking used to.
type CompletePackingResult struct {
	Completed       bool
	Session         omsDomain.PackingSession
	MissingItems    []MissingPackItem
	StockShortfalls []StockShortfall
	// CustomerMessage: oms.sales_order.items_changed was raised -- the
	// customer is told what packing refunded or replaced.
	CustomerMessage bool
}

type CompletePackingInput struct {
	SessionID   string
	CompletedBy string
	// Resolutions decides, per pack scan ID, each stock shortfall a previous
	// attempt reported -- see StockShortfallResolution.
	Resolutions map[string]StockShortfallResolution
	// CustomerMessage is staff's choice to tell the customer what packing
	// refunded or replaced, and their note.
	CustomerMessage CustomerMessageChoice
}

// CompletePackingUseCase is the packing screen's "Finish" action: applies
// every staged order change (substitutes, extra items, refunds -- see
// OrderChangeApplier) after a stock pre-check, then marks the session
// completed and the order packed and fulfilled (picking is optional). Lines
// not fully packed are reported (MissingItems), never blocking -- a manager
// may knowingly ship a partial box. Substituted and refunded units count as
// handled, except a substitute resolved "ship without".
type CompletePackingUseCase struct {
	outbox         eventrecord.Enqueuer
	db             *gorm.DB
	sessionRepo    omsDomain.PackingSessionRepository
	salesOrderRepo omsDomain.SalesOrderRepository
	lineItemRepo   omsDomain.SalesOrderLineItemRepository
	scanRepo       omsDomain.PackScanRepository
	applier        *OrderChangeApplier
	// message tells the customer what packing changed; zero sends none.
	message CustomerMessageDeps
}

func NewCompletePackingUseCase(
	db *gorm.DB,
	sessionRepo omsDomain.PackingSessionRepository,
	salesOrderRepo omsDomain.SalesOrderRepository,
	lineItemRepo omsDomain.SalesOrderLineItemRepository,
	scanRepo omsDomain.PackScanRepository,
	applier *OrderChangeApplier,
	outbox eventrecord.Enqueuer,
) *CompletePackingUseCase {
	return &CompletePackingUseCase{outbox: outbox,
		db: db, sessionRepo: sessionRepo, salesOrderRepo: salesOrderRepo, lineItemRepo: lineItemRepo, scanRepo: scanRepo, applier: applier,
	}
}

// WithCustomerMessage makes finishing tell the customer what packing
// refunded or replaced (#297): staff's choice is kept on the session and,
// when on, oms.sales_order.items_changed is raised once with the session
// completing -- the Message Center sends it afterwards.
func (uc *CompletePackingUseCase) WithCustomerMessage(d CustomerMessageDeps) *CompletePackingUseCase {
	uc.message = d
	return uc
}

func (uc *CompletePackingUseCase) Execute(ctx context.Context, in CompletePackingInput) (*CompletePackingResult, error) {
	note, err := validCustomerNote(in.CustomerMessage.Note)
	if err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}
	if err := validMessageLanguage(in.CustomerMessage.Language); err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}
	notify := false
	var session *omsDomain.PackingSession
	var order *omsDomain.SalesOrder
	var lineItems []omsDomain.SalesOrderLineItem
	var scans []omsDomain.PackScan
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		session, err = uc.sessionRepo.FindByID(ctx, in.SessionID)
		if err != nil {
			return err
		}
		if session.Status != omsDomain.PackingSessionStatusInProgress {
			return omsDomain.ErrPackingSessionNotActive
		}
		if session.Lock().IsHeldByOther(in.CompletedBy, time.Now()) {
			return omsDomain.ErrPackingSessionLocked
		}
		if order, err = uc.salesOrderRepo.FindByID(ctx, session.SalesOrderID); err != nil {
			return err
		}
		if lineItems, err = uc.lineItemRepo.ListBySalesOrder(ctx, session.SalesOrderID); err != nil {
			return err
		}
		if scans, err = uc.scanRepo.ListBySession(ctx, in.SessionID); err != nil {
			return err
		}
		// Kept before anything is applied: a refund it covers is not
		// "under review" for the customer too (RefundsToldInPacking).
		notify, err = uc.keepCustomerMessage(ctx, session, in.CustomerMessage.Send, note, in.CustomerMessage.Language)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}

	changes := packScanChanges(scans)
	shortfalls, err := uc.applier.CheckStockShortfalls(ctx, order.WarehouseID, changes, in.Resolutions)
	if err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}
	if len(shortfalls) > 0 {
		return &CompletePackingResult{StockShortfalls: shortfalls}, nil
	}
	// The applier commits each change in its own transaction (see
	// OrderChangeApplier.Apply), so it runs outside the one below.
	if err := uc.applier.Apply(ctx, OrderChangeStepPacking, "packing session "+in.SessionID, order, lineItems, changes, in.Resolutions, uc.scanRepo); err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}

	result := CompletePackingResult{Completed: true, MissingItems: missingPackItems(lineItems, scans, in.Resolutions)}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		now := time.Now()
		session.Status = omsDomain.PackingSessionStatusCompleted
		session.CompletedAt = &now
		session.CompletedBy = in.CompletedBy
		session.ApplyLock(omsDomain.SessionLock{})
		if err := uc.sessionRepo.Update(ctx, session); err != nil {
			return err
		}
		if err := uc.sessionRepo.ReleaseLock(ctx, session.ID); err != nil {
			return err
		}
		if err := uc.salesOrderRepo.Update(ctx, session.SalesOrderID, map[string]any{"packed": true, "fulfilled": true}); err != nil {
			return err
		}
		if err := recordSession(ctx, uc.outbox, events.PackingSessionCompleted, session.ID, session.SalesOrderID, eventrecord.Data{
			"completed_by": in.CompletedBy, "missing_item_count": len(result.MissingItems), "change_count": len(changes),
			"notify_customer": notify,
		}); err != nil {
			return err
		}
		if notify {
			told, err := uc.raiseItemsChanged(ctx, order, session.ID, lineItems, changes, in.Resolutions, note,
				messageLanguage{language: in.CustomerMessage.Language, remember: in.CustomerMessage.RememberLanguage})
			if err != nil {
				return err
			}
			result.CustomerMessage = told
		}
		if err := recordSalesOrderUpdated(ctx, uc.outbox, session.SalesOrderID, eventrecord.NewChanges().
			Set("packed", order.Packed, true).Set("fulfilled", order.Fulfilled, true), OrderChangeReasonPackingCompleted); err != nil {
			return err
		}
		result.Session = *session
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("completePacking: %w", err)
	}
	return &result, nil
}

// keepCustomerMessage stores staff's choice on the session (Send nil: the
// order's default) and reports whether the customer is to be told. Off
// when the use case has no customer message.
func (uc *CompletePackingUseCase) keepCustomerMessage(ctx context.Context, session *omsDomain.PackingSession, send *bool, note string, language locale.Locale) (bool, error) {
	if uc.message.Sessions == nil {
		return false, nil
	}
	notify := true
	switch {
	case send != nil:
		notify = *send
	case uc.message.Origins != nil:
		origin, err := uc.message.Origins.Of(ctx, session.SalesOrderID)
		if err != nil {
			return false, err
		}
		notify = NotifyCustomerByDefault(origin.Origin)
	}
	if err := uc.message.Sessions.SaveCustomerMessage(ctx, session.ID, notify, note, language); err != nil {
		return false, err
	}
	session.NotifyCustomer, session.CustomerNote, session.CustomerMessageLanguage = &notify, note, language
	return notify, nil
}

// raiseItemsChanged raises oms.sales_order.items_changed for what packing
// really applied -- a substitute shipped without replaced nothing -- when
// it refunded or replaced something; extra items alone tell nobody.
// Keyed by the session: a finish retried sends one message.
func (uc *CompletePackingUseCase) raiseItemsChanged(ctx context.Context, order *omsDomain.SalesOrder, sessionID string, lines []omsDomain.SalesOrderLineItem, changes []omsDomain.StagedChange, resolutions map[string]StockShortfallResolution, note string, lang messageLanguage) (bool, error) {
	summary, err := summarizeForCustomer(ctx, uc.message.Names, uc.message.Prices, changes, lines, func(id string) bool {
		return resolutions[id] == StockShortfallWithoutItem
	})
	if err != nil || summary.Kind() == omsDomain.ItemsChangeNone {
		return false, err
	}
	return true, eventrecord.Record(ctx, uc.outbox, events.SalesOrderItemsChanged, order.ID,
		itemsChangedData(order, sessionID, sessionID, false, summary, note, lang))
}

// packScanChanges is every order change among a session's scans -- plain
// packs change nothing.
func packScanChanges(scans []omsDomain.PackScan) []omsDomain.StagedChange {
	var changes []omsDomain.StagedChange
	for _, s := range scans {
		if c, ok := s.Change(); ok {
			changes = append(changes, c)
		}
	}
	return changes
}

func missingPackItems(lineItems []omsDomain.SalesOrderLineItem, scans []omsDomain.PackScan, resolutions map[string]StockShortfallResolution) []MissingPackItem {
	packedByLineItem := make(map[string]int64, len(scans))
	for _, s := range scans {
		// A substitute staff chose to ship without never replaced anything.
		if s.ActionType == omsDomain.PackScanActionSubstitute && resolutions[s.ID] == StockShortfallWithoutItem {
			continue
		}
		if id, qty := s.Covers(); id != "" {
			packedByLineItem[id] += qty
		}
	}
	var missing []MissingPackItem
	for _, li := range lineItems {
		if !li.IsProduct() {
			continue // nothing to pack
		}
		packed := packedByLineItem[li.ID]
		if packed < li.Quantity {
			missing = append(missing, MissingPackItem{LineItemID: li.ID, Name: li.Name, ExpectedQty: li.Quantity, PackedQty: packed})
		}
	}
	return missing
}
