package oms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type CreateSalesOrderLineItemInput struct {
	SKUID    string
	Name     string
	SKUCode  string
	Quantity int64

	PriceMinorUnits       int64
	SubtotalMinorUnits    int64
	SubtotalTaxMinorUnits int64
	TotalMinorUnits       int64
	TotalTaxMinorUnits    int64
	// TotalIncludesTax: TotalMinorUnits already holds TotalTaxMinorUnits
	// (see SalesOrderLineItem.TotalIncludesTax).
	TotalIncludesTax bool
	// FreeLine is a line with no product, billed under Name and taxed at
	// VATCodeID (see SalesOrderLineItem.FreeLine); SKUID stays empty.
	FreeLine bool
	// VATCodeID is a free line's VAT code; on a product line it is the
	// code chosen over the SKU's (nil: the SKU's). The amounts above are
	// already priced at it.
	VATCodeID *string
	// LedgerAccountID is the line's category (a revenue account); nil
	// books it to the sales account.
	LedgerAccountID *string
}

// CreateSalesOrderInput is what staff fill in from the admin UI for a
// manually-entered sale (e.g. a walk-in the POS wasn't used for). Unlike
// ReceivePOSSalesOrderInput there's no ExternalOrderID from an outside
// system: its origin (Source) carries no external reference.
type CreateSalesOrderInput struct {
	// Source defaults to SalesOrderSourceManual when empty -- the original
	// (and still most common) caller of this use case, the admin UI's
	// manual-order form. application/whatsapp's chat checkout is the one
	// other caller, passing SalesOrderSourceWhatsApp explicitly.
	Source      omsDomain.SalesOrderSource
	Number      string
	OrderKey    string
	Status      omsDomain.SalesOrderStatus // defaults to Pending -- unlike a POS push, a manual order is not necessarily already paid/fulfilled
	WarehouseID string
	CustomerID  *string
	// QuoteID links the order to the quote it was created from.
	QuoteID *string
	// DraftID confirms a draft order (OrderDraft): it is removed in the
	// order's own transaction, so a draft becomes one order at most.
	DraftID *string
	// LayoutID is the layout its confirmation prints in; nil the default.
	LayoutID *string
	// SenderIdentityID is the sender identity its confirmation goes out
	// as; nil follows its workflow's.
	SenderIdentityID *string
	// SalesChannelID is set only by application/storefront's checkout
	// (SalesOrderSourceInternal) -- see SalesOrder.SalesChannelID's doc
	// comment. Nil for every other caller of this use case.
	SalesChannelID    *string
	Billing           omsDomain.Address
	Shipping          omsDomain.Address
	CustomerNote      string
	CustomerReference string

	CurrencyCode            string
	DiscountTotalMinorUnits int64
	ShippingTotalMinorUnits int64
	FeeLabel                string
	FeeTotalMinorUnits      int64
	TaxTotalMinorUnits      int64
	TotalMinorUnits         int64

	PaymentMethod       string
	PaymentMethodTitle  string
	ShippingMethod      string
	ShippingMethodTitle string
	CouponCode          string
	TransactionID       string
	// PaymentProvider/PaymentExternalID are set directly at creation time
	// only by application/storefront.CheckoutCartUseCase, when checkout
	// already verified a card payment succeeded (Stripe Elements) before
	// creating the order -- see SalesOrder.PaymentProvider's own doc
	// comment. Every other caller leaves these empty; the webhook path
	// (application/payments.WebhookDispatchHandler) stamps them later via
	// UpdateSalesOrderUseCase instead, for the hosted-checkout-link flow.
	PaymentProvider   string
	PaymentExternalID string
	DatePaid          *time.Time
	DateCompleted     *time.Time

	OccurredAt time.Time
	LineItems  []CreateSalesOrderLineItemInput
}

type CreateSalesOrderResult struct {
	SalesOrder omsDomain.SalesOrder
	LineItems  []omsDomain.SalesOrderLineItem
}

// CreateSalesOrderUseCase is the admin-UI counterpart to
// ReceivePOSSalesOrderUseCase -- same shape (order+line-items in one
// transaction, then a separate stock movement per line, same accepted
// non-atomicity tradeoff documented on ReceivePOSSalesOrderUseCase), but
// gated on SalesOrderStatus.ReducesStock() rather than unconditionally,
// since a manually-created order might be Pending (no stock impact yet).
type CreateSalesOrderUseCase struct {
	outbox         eventrecord.Enqueuer
	db             *gorm.DB
	salesOrderRepo omsDomain.SalesOrderRepository
	origins        originRecorder
	lineItemRepo   omsDomain.SalesOrderLineItemRepository
	linkRepo       omsDomain.SalesOrderLineItemStockMovementRepository
	skuRepo        skuLookupRepo
	recordMovement recordSaleMovementUC
	numbers        omsDomain.OrderNumbers
	drafts         omsDomain.OrderDraftRepository
}

// WithDrafts lets an order confirm a draft (CreateSalesOrderInput.DraftID).
func (uc *CreateSalesOrderUseCase) WithDrafts(drafts omsDomain.OrderDraftRepository) *CreateSalesOrderUseCase {
	uc.drafts = drafts
	return uc
}

// WithNumbers gives an order sent without a number the tenant's next one
// (CO-1001, ...), in the order's own transaction.
func (uc *CreateSalesOrderUseCase) WithNumbers(numbers omsDomain.OrderNumbers) *CreateSalesOrderUseCase {
	uc.numbers = numbers
	return uc
}

func NewCreateSalesOrderUseCase(db *gorm.DB, salesOrderRepo omsDomain.SalesOrderRepository, origins originRecorder, lineItemRepo omsDomain.SalesOrderLineItemRepository, linkRepo omsDomain.SalesOrderLineItemStockMovementRepository, skuRepo skuLookupRepo, recordMovement recordSaleMovementUC, outbox eventrecord.Enqueuer) *CreateSalesOrderUseCase {
	return &CreateSalesOrderUseCase{outbox: outbox, db: db, salesOrderRepo: salesOrderRepo, origins: origins, lineItemRepo: lineItemRepo, linkRepo: linkRepo, skuRepo: skuRepo, recordMovement: recordMovement}
}

func (uc *CreateSalesOrderUseCase) Execute(ctx context.Context, in CreateSalesOrderInput) (*CreateSalesOrderResult, error) {
	if len(in.LineItems) == 0 {
		return nil, fmt.Errorf("createSalesOrder: %w", omsDomain.ErrEmptyLineItems)
	}
	if err := validateLineInputs(in.LineItems); err != nil {
		return nil, fmt.Errorf("createSalesOrder: %w", err)
	}
	status := in.Status
	if status == "" {
		status = omsDomain.SalesOrderStatusPending
	}
	source := in.Source
	if source == "" {
		source = omsDomain.SalesOrderSourceManual
	}
	stockReducing := status.ReducesStock()

	var order *omsDomain.SalesOrder
	var createdLineItems []omsDomain.SalesOrderLineItem
	if in.DraftID != nil && uc.drafts == nil {
		return nil, fmt.Errorf("createSalesOrder: %w", omsDomain.ErrDraftNotFound)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if in.DraftID != nil {
			if err := uc.drafts.Delete(ctx, *in.DraftID); err != nil {
				return err
			}
		}
		now := time.Now()
		number := in.Number
		if number == "" && uc.numbers != nil {
			var err error
			if number, err = uc.numbers.Next(ctx); err != nil {
				return err
			}
		}
		newOrder := omsDomain.SalesOrder{
			TenantID: tenant.IDFromContext(ctx), Number: number, Status: status,
			WarehouseID: in.WarehouseID, CustomerID: in.CustomerID, QuoteID: in.QuoteID, SalesChannelID: in.SalesChannelID, Billing: in.Billing, Shipping: in.Shipping,
			CustomerNote: in.CustomerNote, CustomerReference: strings.TrimSpace(in.CustomerReference), LayoutID: in.LayoutID, SenderIdentityID: in.SenderIdentityID, CurrencyCode: in.CurrencyCode,
			DiscountTotalMinorUnits: in.DiscountTotalMinorUnits, ShippingTotalMinorUnits: in.ShippingTotalMinorUnits,
			FeeLabel: in.FeeLabel, FeeTotalMinorUnits: in.FeeTotalMinorUnits,
			TaxTotalMinorUnits: in.TaxTotalMinorUnits, TotalMinorUnits: in.TotalMinorUnits,
			PaymentMethod: in.PaymentMethod, PaymentMethodTitle: in.PaymentMethodTitle,
			ShippingMethod: in.ShippingMethod, ShippingMethodTitle: in.ShippingMethodTitle, CouponCode: in.CouponCode, TransactionID: in.TransactionID,
			PaymentProvider: in.PaymentProvider, PaymentExternalID: in.PaymentExternalID,
			DatePaid: in.DatePaid, DateCompleted: in.DateCompleted,
			OccurredAt: in.OccurredAt, CreatedAt: now, UpdatedAt: now,
			StockDecremented: stockReducing,
			// See SalesOrder.Fulfilled's doc -- a manually-created order
			// defaults to Pending (not fulfilled) unless staff explicitly
			// enters it as already Completed.
			Fulfilled: status == omsDomain.SalesOrderStatusCompleted,
		}
		if err := uc.salesOrderRepo.Create(ctx, &newOrder); err != nil {
			return err
		}
		// Made here: no external order id; the order key (WhatsApp/storefront
		// send one) is kept on the origin.
		if err := uc.origins.Record(ctx, integrationsDomain.SalesOrderOriginInput{
			TenantID: newOrder.TenantID, SalesOrderID: newOrder.ID, Origin: integrationsDomain.Origin(source),
			ExternalKey: in.OrderKey, CreatedAt: now,
		}); err != nil {
			return err
		}
		for _, li := range in.LineItems {
			lineItem := newOrderLineItem(ctx, uc.skuRepo, newOrder.ID, li, now)
			if err := uc.lineItemRepo.Create(ctx, &lineItem); err != nil {
				return err
			}
			createdLineItems = append(createdLineItems, lineItem)
		}
		order = &newOrder
		return recordSalesOrderCreated(ctx, uc.outbox, newOrder, source, len(createdLineItems))
	})
	if err != nil {
		return nil, fmt.Errorf("createSalesOrder: %w", err)
	}
	result := &CreateSalesOrderResult{SalesOrder: *order, LineItems: createdLineItems}
	if !stockReducing {
		return result, nil
	}

	// A short line doesn't fail the order (it exists already): it's left
	// pending and the order flagged for Stock issues, like a status change
	// into a stock-reducing status (decrementLineItems).
	pending, err := allocateLineItems(ctx, uc.db, uc.lineItemRepo, uc.linkRepo, uc.skuRepo, uc.recordMovement, uc.outbox,
		in.WarehouseID, createdLineItems, fmt.Sprintf("manual sale %s", order.ID), in.OccurredAt)
	if err != nil {
		return nil, fmt.Errorf("createSalesOrder: %w", err)
	}
	if len(pending) > 0 {
		if err := setOrderNeedsStockReview(ctx, uc.db, uc.salesOrderRepo, uc.outbox, order.ID, true, OrderChangeReasonStockShortfall); err != nil {
			return nil, fmt.Errorf("createSalesOrder: %w", err)
		}
		result.SalesOrder.NeedsStockReview = true
		for _, i := range pending {
			if result.LineItems[i].SKUID != nil {
				result.LineItems[i].StockStatus = omsDomain.StockStatusPending
			}
		}
	}
	return result, nil
}

// newOrderLineItem is a line as the admin form sent it, with the SKU's tax
// class snapshotted unless the line chose its own VAT code. Best-effort only: unlike the POS/Woo paths, this has
// never validated SKUID against the skus table (the FK constraint is the
// only thing that ever has) -- a lookup failure here must not turn into a
// new way for an order write to fail. VATCodeID just stays nil (see its
// doc comment).
func newOrderLineItem(ctx context.Context, skuRepo skuLookupRepo, orderID string, li CreateSalesOrderLineItemInput, now time.Time) omsDomain.SalesOrderLineItem {
	if li.FreeLine {
		return omsDomain.SalesOrderLineItem{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, Name: strings.TrimSpace(li.Name), Quantity: li.Quantity,
			PriceMinorUnits: li.PriceMinorUnits, SubtotalMinorUnits: li.SubtotalMinorUnits,
			SubtotalTaxMinorUnits: li.SubtotalTaxMinorUnits, TotalMinorUnits: li.TotalMinorUnits,
			TotalTaxMinorUnits: li.TotalTaxMinorUnits, TotalIncludesTax: li.TotalIncludesTax, VATCodeID: li.VATCodeID,
			LedgerAccountID: li.LedgerAccountID, FreeLine: true, CreatedAt: now,
		}
	}
	vatCodeID := li.VATCodeID
	if vatCodeID == nil {
		if sku, err := skuRepo.FindByID(ctx, li.SKUID); err == nil {
			vatCodeID = sku.VATCodeID
		}
	}
	skuID := li.SKUID
	return omsDomain.SalesOrderLineItem{
		TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, SKUID: &skuID,
		Name: li.Name, SKUCode: li.SKUCode, Quantity: li.Quantity,
		PriceMinorUnits: li.PriceMinorUnits, SubtotalMinorUnits: li.SubtotalMinorUnits,
		SubtotalTaxMinorUnits: li.SubtotalTaxMinorUnits, TotalMinorUnits: li.TotalMinorUnits,
		TotalTaxMinorUnits: li.TotalTaxMinorUnits, TotalIncludesTax: li.TotalIncludesTax, VATCodeID: vatCodeID,
		LedgerAccountID: li.LedgerAccountID, CreatedAt: now,
	}
}

// validateLineInputs: a product line names its SKU; a free line has a
// description to bill under.
func validateLineInputs(lines []CreateSalesOrderLineItemInput) error {
	for _, li := range lines {
		switch {
		case li.FreeLine && strings.TrimSpace(li.Name) == "":
			return omsDomain.ErrFreeLineNeedsName
		case !li.FreeLine && li.SKUID == "":
			return omsDomain.ErrLineNeedsSKU
		}
	}
	return nil
}
