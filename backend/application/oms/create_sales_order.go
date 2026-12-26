package oms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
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
	// Language is the language the order was placed in; "" unknown. One
	// CommerceOS does not speak is kept as unknown.
	Language locale.Locale

	CurrencyCode string
	// DiscountTotalMinorUnits is an order-level discount: the part of it
	// the goods lines do not already carry (Subtotal less Total) is spread
	// over them (see spreadOrderDiscount), priced like the lines.
	DiscountTotalMinorUnits int64
	// ShippingTotalMinorUnits, FeeLabel and FeeTotalMinorUnits are the
	// order's shipping and fee given as totals, priced like the goods;
	// read only when ChargeLines is empty.
	ShippingTotalMinorUnits int64
	FeeLabel                string
	FeeTotalMinorUnits      int64
	// ChargeLines are the order's shipping and fees, each with its own
	// VAT; they replace the totals above.
	ChargeLines []ChargeLineInput
	// TaxTotalMinorUnits is the order's VAT as sent; when the order has
	// charges or a discount was spread it is the lines' VAT instead (a
	// shop that keeps VAT codes: the lines' VAT is then known).
	TaxTotalMinorUnits int64
	TotalMinorUnits    int64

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
	// LineItems are the goods lines; ChargeLines its shipping and fees.
	LineItems   []omsDomain.SalesOrderLineItem
	ChargeLines []omsDomain.SalesOrderLineItem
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
	vatCodes       lineVATCodes
}

// WithDrafts lets an order confirm a draft (CreateSalesOrderInput.DraftID).
func (uc *CreateSalesOrderUseCase) WithDrafts(drafts omsDomain.OrderDraftRepository) *CreateSalesOrderUseCase {
	uc.drafts = drafts
	return uc
}

// consumeDraft removes the draft the order confirms. Confirming removes
// it, so a caller who may create orders but not discard any draft
// (tenant.OwnRecordsOnly, set by the role guard) may confirm only a draft
// they started (#231 follow-up); the extra lookup runs only then.
func (uc *CreateSalesOrderUseCase) consumeDraft(ctx context.Context, id string) error {
	if tenant.OwnRecordsOnly(ctx) {
		d, err := uc.drafts.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if err := d.MayChange(tenant.UserIDFromContext(ctx), true); err != nil {
			return err
		}
	}
	return uc.drafts.Delete(ctx, id)
}

// WithNumbers gives an order sent without a number the tenant's next one
// (CO-1001, ...), in the order's own transaction.
func (uc *CreateSalesOrderUseCase) WithNumbers(numbers omsDomain.OrderNumbers) *CreateSalesOrderUseCase {
	uc.numbers = numbers
	return uc
}

func NewCreateSalesOrderUseCase(db *gorm.DB, salesOrderRepo omsDomain.SalesOrderRepository, origins originRecorder, lineItemRepo omsDomain.SalesOrderLineItemRepository, linkRepo omsDomain.SalesOrderLineItemStockMovementRepository, skuRepo skuLookupRepo, recordMovement recordSaleMovementUC, outbox eventrecord.Enqueuer, vatCodes lineVATCodes) *CreateSalesOrderUseCase {
	return &CreateSalesOrderUseCase{outbox: outbox, db: db, salesOrderRepo: salesOrderRepo, origins: origins, lineItemRepo: lineItemRepo, linkRepo: linkRepo, skuRepo: skuRepo, recordMovement: recordMovement, vatCodes: vatCodes}
}

func (uc *CreateSalesOrderUseCase) Execute(ctx context.Context, in CreateSalesOrderInput) (*CreateSalesOrderResult, error) {
	if len(in.LineItems) == 0 {
		return nil, fmt.Errorf("createSalesOrder: %w", omsDomain.ErrEmptyLineItems)
	}
	if err := validateLineInputs(in.LineItems); err != nil {
		return nil, fmt.Errorf("createSalesOrder: %w", err)
	}
	charges := in.ChargeLines
	if len(charges) == 0 {
		charges = legacyCharges(in.ShippingTotalMinorUnits, in.ShippingMethodTitle, in.FeeLabel, in.FeeTotalMinorUnits, goodsIncludeTax(in.LineItems))
	}
	if err := validateCharges(charges); err != nil {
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
	var createdLineItems, createdCharges []omsDomain.SalesOrderLineItem
	if in.DraftID != nil && uc.drafts == nil {
		return nil, fmt.Errorf("createSalesOrder: %w", omsDomain.ErrDraftNotFound)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if in.DraftID != nil {
			if err := uc.consumeDraft(ctx, *in.DraftID); err != nil {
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
			CustomerNote: in.CustomerNote, CustomerReference: strings.TrimSpace(in.CustomerReference), Language: locale.Known(in.Language), LayoutID: in.LayoutID, SenderIdentityID: in.SenderIdentityID, CurrencyCode: in.CurrencyCode,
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
		vatCodes, err := uc.vatCodes.ForOrder(ctx, "")
		if err != nil {
			return err
		}
		goods, chargeLines := pricedOrderLines(ctx, uc.skuRepo, vatCodes, in.LineItems, charges, in.DiscountTotalMinorUnits, now)
		if vatCodes.Uses() && (len(chargeLines) > 0 || in.DiscountTotalMinorUnits > 0) {
			newOrder.TaxTotalMinorUnits = linesTax(goods, chargeLines)
		}
		// The columns kept for older orders say what the charge lines do.
		ct := omsDomain.ChargeTotalsOf(chargeLines)
		newOrder.ShippingTotalMinorUnits, newOrder.FeeLabel, newOrder.FeeTotalMinorUnits = ct.ShippingMinorUnits, ct.FeeLabel, ct.FeeMinorUnits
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
		if createdLineItems, err = createLines(ctx, uc.lineItemRepo, newOrder.ID, goods); err != nil {
			return err
		}
		if createdCharges, err = createLines(ctx, uc.lineItemRepo, newOrder.ID, chargeLines); err != nil {
			return err
		}
		if err := vatCodes.Done(ctx, newOrder.ID); err != nil {
			return err
		}
		order = &newOrder
		return recordSalesOrderCreated(ctx, uc.outbox, newOrder, source, len(createdLineItems))
	})
	if err != nil {
		return nil, fmt.Errorf("createSalesOrder: %w", err)
	}
	result := &CreateSalesOrderResult{SalesOrder: *order, LineItems: createdLineItems, ChargeLines: createdCharges}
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

// pricedOrderLines are an order's goods lines as sent, with the part of
// an order-level discount they do not carry yet spread over them, and its
// charge lines priced after them (a charge that follows the goods follows
// what was paid for them). Neither is stored yet.
func pricedOrderLines(ctx context.Context, skuRepo skuLookupRepo, vatCodes *apptax.OrderCodes, lines []CreateSalesOrderLineItemInput, charges []ChargeLineInput, discount int64, now time.Time) (goods, chargeLines []omsDomain.SalesOrderLineItem) {
	goods = make([]omsDomain.SalesOrderLineItem, 0, len(lines))
	for _, li := range lines {
		goods = append(goods, newOrderLineItem(ctx, skuRepo, vatCodes, "", li, now))
	}
	spreadOrderDiscount(vatCodes, goods, discount)
	return goods, chargeLineItems(vatCodes, tenant.IDFromContext(ctx), goods, charges, now)
}

// createLines stores lines on an order, returning them with their ids.
func createLines(ctx context.Context, repo omsDomain.SalesOrderLineItemRepository, orderID string, lines []omsDomain.SalesOrderLineItem) ([]omsDomain.SalesOrderLineItem, error) {
	out := make([]omsDomain.SalesOrderLineItem, 0, len(lines))
	for _, l := range lines {
		l.SalesOrderID = orderID
		if err := repo.Create(ctx, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// validateCharges: a charge is shipping or a fee.
func validateCharges(charges []ChargeLineInput) error {
	for _, c := range charges {
		if !c.Kind.IsCharge() {
			return omsDomain.ErrChargeKind
		}
	}
	return nil
}

// newOrderLineItem is a line as the admin form sent it. Its VAT code is
// the one the user chose; otherwise the shop's code for what the line
// charged, the way a channel's lines get theirs (codedLine). The SKU
// lookup is best-effort only: unlike the POS/Woo paths, this has never
// validated SKUID against the skus table (the FK constraint is the only
// thing that ever has) -- a lookup failure here must not turn into a new
// way for an order write to fail; the line is then coded by its rate.
func newOrderLineItem(ctx context.Context, skuRepo skuLookupRepo, vatCodes *apptax.OrderCodes, orderID string, li CreateSalesOrderLineItemInput, now time.Time) omsDomain.SalesOrderLineItem {
	line := omsDomain.SalesOrderLineItem{
		TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, Name: li.Name, Quantity: li.Quantity,
		PriceMinorUnits: li.PriceMinorUnits, SubtotalMinorUnits: li.SubtotalMinorUnits,
		SubtotalTaxMinorUnits: li.SubtotalTaxMinorUnits, TotalMinorUnits: li.TotalMinorUnits,
		TotalTaxMinorUnits: li.TotalTaxMinorUnits, TotalIncludesTax: li.TotalIncludesTax,
		LedgerAccountID: li.LedgerAccountID, Kind: omsDomain.LineKindProduct, CreatedAt: now,
	}
	var productCode *string
	if li.FreeLine {
		line.Name, line.Kind = strings.TrimSpace(li.Name), omsDomain.LineKindFree
	} else {
		skuID := li.SKUID
		line.SKUID, line.SKUCode = &skuID, li.SKUCode
		if li.VATCodeID == nil {
			if sku, err := skuRepo.FindByID(ctx, li.SKUID); err == nil {
				productCode = sku.VATCodeID
			}
		}
	}
	line.VATCodeID = li.VATCodeID
	if line.VATCodeID == nil {
		line.VATCodeID = codedLine(vatCodes, line, productCode)
	}
	return line
}

// codedLine is the shop's VAT code for what a line made here charged; nil,
// counted for OrderCodes.Done, when none fits.
func codedLine(vatCodes *apptax.OrderCodes, line omsDomain.SalesOrderLineItem, productCode *string) *string {
	return vatCodes.Pick(vat.SoldLine{
		Net: line.TotalExclTax(), Tax: line.TotalTaxMinorUnits, Quantity: line.Quantity,
		TaxKnown: true, ProductCodeID: productCode,
	})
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
