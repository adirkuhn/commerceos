package storefront

import (
	"context"
	"fmt"
	"time"

	appcoupons "github.com/adirkuhn/commerceos/application/coupons"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	couponsDomain "github.com/adirkuhn/commerceos/domain/coupons"
	storefrontDomain "github.com/adirkuhn/commerceos/domain/storefront"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// checkoutTotals is computeTotals' full result -- carries everything both
// Execute (to build the order) and EstimateTotal (to quote a
// PaymentIntent) need, computed exactly once per call so the two can never
// disagree on what a cart is about to cost.
type checkoutTotals struct {
	LineItems           []appoms.CreateSalesOrderLineItemInput
	ChargeLines         []appoms.ChargeLineInput
	SubtotalMinorUnits  int64
	TaxTotalMinorUnits  int64
	ShippingMinorUnits  int64
	ShippingMethodTitle string
	DiscountMinorUnits  int64
	CouponCode          string
	CouponID            string
	TotalMinorUnits     int64
	CurrencyCode        string
}

// computeTotals prices a cart for checkout (see priceCart): shipping
// includes VAT or not as the channel says.
func (uc *CheckoutCartUseCase) computeTotals(ctx context.Context, cart *storefrontDomain.Cart, shippingIncludesVAT bool, shipping CheckoutAddressInput, wantShippingTitle string) (*checkoutTotals, error) {
	codes, err := uc.loadVATCodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("load tax config: %w", err)
	}

	var subtotal int64
	currency := ""
	for _, item := range cart.Items {
		subtotal += item.Quantity * item.PriceMinorUnits
		currency = item.CurrencyCode
	}
	// Best-effort: NL/BE only (MyParcel's own API constraint), and only
	// when a MyParcel connection + a house number are both available --
	// see estimateShipping's own doc comment. Every other case (no
	// connection, unsupported country, address we can't parse a number
	// out of, a failed MyParcel call) falls back to 0, never blocking
	// checkout.
	shippingAmount, shippingMethodTitle := uc.resolveShipping(ctx, shipping, wantShippingTitle)

	// Unlike shipping, a coupon the shopper explicitly attached is never
	// best-effort: if it's no longer redeemable (or the cart no longer
	// meets its minimum -- e.g. an item was removed after applying it),
	// checkout fails with a clear error rather than silently dropping the
	// discount the shopper is expecting.
	discountAmount, couponID, err := uc.resolveCouponDiscount(ctx, cart.CouponCode, subtotal, currency)
	if err != nil {
		return nil, err
	}
	couponCode := ""
	if cart.CouponCode != nil {
		couponCode = *cart.CouponCode
	}

	priced := priceCart(cart.Items, codes, discountAmount, shippingAmount, shippingMethodTitle, shippingIncludesVAT)

	return &checkoutTotals{
		LineItems: priced.LineItems, ChargeLines: priced.ChargeLines, SubtotalMinorUnits: subtotal, TaxTotalMinorUnits: priced.Tax,
		ShippingMinorUnits: shippingAmount, ShippingMethodTitle: shippingMethodTitle,
		DiscountMinorUnits: discountAmount, CouponCode: couponCode, CouponID: couponID,
		TotalMinorUnits: priced.Total, CurrencyCode: currency,
	}, nil
}

// resolveCouponDiscount returns (0, "", nil) when couponCode is nil (no
// coupon attached to this cart). Otherwise re-loads the coupon fresh (see
// Cart.CouponCode's own doc comment on why the cart never caches a
// discount amount) and re-checks both IsRedeemable and MeetsMinSubtotal --
// either failing returns an error that Execute propagates, never silently
// drops the discount. Returns the coupon's ID (for IncrementTimesUsed)
// alongside the amount.
func (uc *CheckoutCartUseCase) resolveCouponDiscount(ctx context.Context, couponCode *string, subtotal int64, channelCurrency string) (int64, string, error) {
	if couponCode == nil {
		return 0, "", nil
	}
	var coupon *couponsDomain.Coupon
	var effective couponsDomain.Coupon
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		coupon, err = uc.couponRepo.FindByCode(ctx, *couponCode)
		if err != nil {
			return err
		}
		if coupon == nil {
			return nil
		}
		effective, err = appcoupons.EffectiveCoupon(ctx, *coupon, channelCurrency, uc.couponCurrencyRepo, uc.fxRepo)
		return err
	})
	if err != nil {
		return 0, "", err
	}
	if coupon == nil || !coupon.IsRedeemable(time.Now()) {
		return 0, "", couponsDomain.ErrCouponNotRedeemable
	}
	if !coupon.MeetsMinSubtotal(subtotal) {
		return 0, "", couponsDomain.ErrCouponMinSubtotalNotMet
	}
	return effective.DiscountForSubtotal(subtotal), coupon.ID, nil
}

func (uc *CheckoutCartUseCase) loadVATCodes(ctx context.Context) ([]vat.Code, error) {
	var codes []vat.Code
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		codes, err = uc.vatCodes.List(ctx)
		return err
	})
	return codes, err
}

// computeLineTax applies the line's VAT code (else the shop's default
// sales code) to lineSubtotal -- 0 when neither is found, same "unset
// means unset, never an error" convention as settings.TenantSettings'
// zero-value fields.
func computeLineTax(lineSubtotal int64, vatCodeID *string, codes []vat.Code) int64 {
	rate, _ := vat.RateOf(codes, vatCodeID)
	return lineSubtotal * int64(rate) / 10000
}
