package storefront

import (
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	storefrontDomain "github.com/adirkuhn/commerceos/domain/storefront"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// cartPricing is a cart priced for checkout: its lines after the coupon,
// its shipping split over the goods' VAT codes, and what it all comes to.
type cartPricing struct {
	LineItems   []appoms.CreateSalesOrderLineItemInput
	ChargeLines []appoms.ChargeLineInput
	Subtotal    int64
	Tax         int64
	Total       int64
}

// priceCart prices a cart's items (prices without VAT, VAT on top at each
// item's code, else the shop's default) with an order-level discount
// spread over them, so VAT is charged on what is paid, and shipping that
// follows the VAT of the goods: with shippingIncludesVAT the shipping
// price as shoppers see it includes VAT (taken out of it), otherwise VAT
// comes on top of it.
func priceCart(items []storefrontDomain.CartItem, codes []vat.Code, discount, shipping int64, shippingTitle string, shippingIncludesVAT bool) cartPricing {
	var p cartPricing
	subtotals := make([]int64, len(items))
	for i, item := range items {
		subtotals[i] = item.Quantity * item.PriceMinorUnits
		p.Subtotal += subtotals[i]
	}
	shares := omsDomain.SpreadDiscount(subtotals, discount)
	goods := make([]vat.GoodsNet, 0, len(items))
	var goodsTotal int64
	for i, item := range items {
		total := subtotals[i] - shares[i]
		tax := computeLineTax(total, item.VATCodeID, codes)
		p.LineItems = append(p.LineItems, appoms.CreateSalesOrderLineItemInput{
			SKUID: item.SKUID, Name: item.ProductName, SKUCode: item.SKUCode, Quantity: item.Quantity,
			PriceMinorUnits: item.PriceMinorUnits, SubtotalMinorUnits: subtotals[i], SubtotalTaxMinorUnits: computeLineTax(subtotals[i], item.VATCodeID, codes),
			TotalMinorUnits: total, TotalTaxMinorUnits: tax,
		})
		goods = append(goods, vat.GoodsNet{CodeID: codeOrDefault(item.VATCodeID, codes), Net: total})
		goodsTotal += total + tax
		p.Tax += tax
	}
	p.Total = goodsTotal
	for _, share := range vat.FollowGoods(goods, shipping) {
		var code *string
		if share.CodeID != "" {
			id := share.CodeID
			code = &id
		}
		rate, _ := vat.RateOf(codes, code)
		a := omsDomain.PriceCharge(share.Amount, int64(rate), shippingIncludesVAT)
		tax := a.TotalTax
		p.ChargeLines = append(p.ChargeLines, appoms.ChargeLineInput{
			Kind: omsDomain.LineKindShipping, Name: shippingTitle, TotalMinorUnits: share.Amount,
			TotalIncludesTax: shippingIncludesVAT, VATCodeID: code, TotalTaxMinorUnits: &tax,
		})
		p.Tax += tax
		p.Total += share.Amount
		if !shippingIncludesVAT {
			p.Total += tax
		}
	}
	return p
}

// codeOrDefault is an item's VAT code, else the shop's default; "" when
// it has neither.
func codeOrDefault(id *string, codes []vat.Code) string {
	if id != nil {
		return *id
	}
	for _, c := range codes {
		if c.IsDefault {
			return c.ID
		}
	}
	return ""
}
