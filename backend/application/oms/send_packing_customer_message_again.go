package oms

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// latestPackingFinder is omsDomain.PackingCustomerMessageRepository
// narrowed to finding the order's last packing.
type latestPackingFinder interface {
	LatestCompletedBySalesOrder(ctx context.Context, salesOrderID string) (*omsDomain.PackingSession, error)
}

// SendPackingCustomerMessageAgainUseCase is the order page's "Send again"
// for the packing changes message: it raises
// oms.sales_order.items_changed once more for the order's last finished
// packing, from what it applied and with staff's note, under a new message
// key -- the Message Center sends it as a new message (e.g. after the
// mail server was down). ErrNoPackingCustomerMessage when that packing
// refunded or replaced nothing.
type SendPackingCustomerMessageAgainUseCase struct {
	db        *gorm.DB
	sessions  latestPackingFinder
	orders    omsDomain.SalesOrderRepository
	lineItems omsDomain.SalesOrderLineItemRepository
	scans     omsDomain.PackScanRepository
	names     skuNameFinder
	prices    addedItemPricer
	outbox    eventrecord.Enqueuer
}

func NewSendPackingCustomerMessageAgainUseCase(db *gorm.DB, sessions latestPackingFinder, orders omsDomain.SalesOrderRepository,
	lineItems omsDomain.SalesOrderLineItemRepository, scans omsDomain.PackScanRepository, names skuNameFinder, outbox eventrecord.Enqueuer) *SendPackingCustomerMessageAgainUseCase {
	return &SendPackingCustomerMessageAgainUseCase{db: db, sessions: sessions, orders: orders, lineItems: lineItems, scans: scans, names: names, outbox: outbox}
}

func (uc *SendPackingCustomerMessageAgainUseCase) Execute(ctx context.Context, salesOrderID string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.orders.FindByID(ctx, salesOrderID)
		if err != nil {
			return err
		}
		session, err := uc.sessions.LatestCompletedBySalesOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		if session == nil {
			return ErrNoPackingCustomerMessage
		}
		lines, err := uc.lineItems.ListBySalesOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		scans, err := uc.scans.ListBySession(ctx, session.ID)
		if err != nil {
			return err
		}
		var applied []omsDomain.StagedChange
		for _, c := range packScanChanges(scans) {
			if c.ReplayedAt != nil {
				applied = append(applied, c)
			}
		}
		summary, err := summarizeForCustomer(ctx, uc.names, uc.prices, applied, lines, nil)
		if err != nil {
			return err
		}
		if summary.Kind() == omsDomain.ItemsChangeNone {
			return ErrNoPackingCustomerMessage
		}
		key := session.ID + ":again:" + idgen.NewV4()
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderItemsChanged, order.ID,
			itemsChangedData(order, session.ID, key, true, summary, session.CustomerNote, messageLanguage{language: session.CustomerMessageLanguage}))
	})
	if err != nil {
		return fmt.Errorf("sendPackingCustomerMessageAgain: %w", err)
	}
	return nil
}

// refundToldFinder is omsDomain.PackingCustomerMessageRepository narrowed
// to what packing told the customer.
type refundToldFinder interface {
	RefundToldToCustomer(ctx context.Context, salesOrderID, lineItemID string) (bool, error)
}

// RefundsToldInPacking tells the Message Center a refund's customer was
// told already: payments.refund.manual_review_required or
// payments.refund.issued for a line that a packing session with the
// customer message on refunded. The customer got "we will refund" from
// packing and does not get "Refund under review" or "Refund issued" for
// the same refund too: one refund, one message (#342). Runs in the
// caller's transaction.
type RefundsToldInPacking struct {
	Packing refundToldFinder
}

func (r RefundsToldInPacking) Suppressed(ctx context.Context, payload map[string]any) (bool, error) {
	orderID, _ := payload["sales_order_id"].(string)
	lineID, _ := payload["line_item_id"].(string)
	if orderID == "" || lineID == "" {
		return false, nil
	}
	told, err := r.Packing.RefundToldToCustomer(ctx, orderID, lineID)
	if err != nil {
		return false, fmt.Errorf("refundsToldInPacking: %w", err)
	}
	return told, nil
}

// WithPrices prices the items added with a price, which come off the
// refund in the message (#335); without it they are priced at unit price
// × quantity.
func (uc *SendPackingCustomerMessageAgainUseCase) WithPrices(p addedItemPricer) *SendPackingCustomerMessageAgainUseCase {
	uc.prices = p
	return uc
}
