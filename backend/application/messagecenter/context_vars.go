package messagecenter

import (
	"strings"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// loadedOrder is everything a message about one sales order can show:
// the order, its customer (nil for a guest), its lines, and its current
// shipment (nil before one exists) with the link to track it.
type loadedOrder struct {
	order *omsDomain.SalesOrder
	// source is where the order came from (its origin, COM-15).
	source   string
	customer *customersDomain.Customer
	lines    []omsDomain.SalesOrderLineItem
	// charges are its shipping and fee lines.
	charges     []omsDomain.SalesOrderLineItem
	shipment    *shippingDomain.Shipment
	trackingURL string
}

// storeVars are the store's own details -- domain/messagecenter.StoreVariables.
func storeVars(p *settingsDomain.CompanyProfile) map[string]any {
	if p == nil {
		p = &settingsDomain.CompanyProfile{}
	}
	name := p.TradingName
	if name == "" {
		name = p.LegalName
	}
	a := p.Address
	address := joinNonEmpty(", ",
		joinNonEmpty(" ", a.Street, a.HouseNumber),
		joinNonEmpty(" ", a.PostalCode, a.City),
		a.Country)
	return map[string]any{"store_name": name, "store_email": p.Email, "store_phone": p.Phone, "store_address": address}
}

// orderVars are one order's details -- domain/messagecenter.OrderVariables
// -- with money in the order's currency and dates in the tenant's format,
// both written in lang.
func orderVars(lo *loadedOrder, lang locale.Locale, dateFormat settingsDomain.DateFormat) map[string]any {
	o := lo.order
	money := func(minor int64) string { return lang.FormatMoney(minor, o.CurrencyCode) }

	first, last, email := o.Billing.FirstName, o.Billing.LastName, o.Billing.Email
	if c := lo.customer; c != nil {
		first, last = c.FirstName, c.LastName
		if c.Email != "" {
			email = c.Email
		}
	}

	items := make([]any, len(lo.lines))
	var subtotal int64
	for i, l := range lo.lines {
		subtotal += l.TotalMinorUnits
		items[i] = map[string]any{
			"name": l.Name, "sku": l.SKUCode, "quantity": l.Quantity,
			"unit_price": money(l.PriceMinorUnits), "total": money(l.TotalMinorUnits),
		}
	}

	s := o.Shipping
	carrier, barcode := "", ""
	if lo.shipment != nil {
		carrier, barcode = lo.shipment.Carrier.String(), lo.shipment.Barcode
	}

	return map[string]any{
		"customer_name": first, "customer_first_name": first, "customer_last_name": last, "customer_email": email,
		"order_number": o.Number, "order_date": dateFormat.Format(o.OccurredAt),
		"order_status": string(o.Status), "order_source": lo.source, "order_status_label": mcDomain.OrderStatusLabel(string(o.Status), lang),
		"items": items, "item_count": len(lo.lines),
		"subtotal": money(subtotal), "shipping_total": money(omsDomain.ChargeTotalsOf(lo.charges).ShippingMinorUnits),
		"discount_total": money(o.DiscountTotalMinorUnits), "tax_total": money(o.TaxTotalMinorUnits),
		"order_total":   money(o.TotalMinorUnits),
		"shipping_name": joinNonEmpty(" ", s.FirstName, s.LastName),
		"shipping_address": joinNonEmpty(", ",
			joinNonEmpty(" ", s.Address1, s.Address2),
			joinNonEmpty(" ", s.Postcode, s.City),
			s.Country),
		"shipping_method": o.ShippingMethodTitle, "payment_method": o.PaymentMethodTitle, "customer_note": o.CustomerNote,
		"carrier": carrier, "tracking_barcode": barcode, "tracking_url": lo.trackingURL,
	}
}

// eventVars are values derived from an event's own payload, e.g. a
// refund's amount in the order's currency. A refund paid back (#342) also
// gives what the order's refunds add up to (refunded_total), what is left
// of it (remaining_total) and refund_full when that is nothing.
func eventVars(payload map[string]any, lo *loadedOrder, lang locale.Locale) map[string]any {
	out := map[string]any{}
	if lo == nil {
		return out
	}
	money := func(field, name string) {
		if amount, ok := payload[field].(float64); ok {
			out[name] = lang.FormatMoney(int64(amount), lo.order.CurrencyCode)
		}
	}
	money("amount_minor_units", "refund_amount")
	if _, ok := payload["refunded_total_minor_units"]; ok {
		money("refunded_total_minor_units", "refunded_total")
		money("remaining_minor_units", "remaining_total")
		full, _ := payload["full"].(bool)
		out["refund_full"] = full
	}
	return out
}

// changeVars are the packing changes message's values (see
// mcDomain.TriggerItemsChanged): each refunded item's amount and the
// refund total in the order's currency, and how many of each change there
// are, so a template can leave out an empty block. data is the event's
// payload with an EntityAction's data fields lifted; nothing without
// change lists.
func changeVars(data map[string]any, lo *loadedOrder, lang locale.Locale) map[string]any {
	out := map[string]any{}
	if _, ok := data["change_kind"]; !ok {
		return out
	}
	currency, _ := data["currency_code"].(string)
	if lo != nil {
		currency = lo.order.CurrencyCode
	}
	money := func(v any) string { return lang.FormatMoney(intOf(v), currency) }
	refunded := listOf(data["refunded_items"])
	for i, r := range refunded {
		row := copyRow(r)
		row["amount"] = money(row["amount_minor_units"])
		refunded[i] = row
	}
	out["refunded_items"], out["refunded_item_count"] = refunded, len(refunded)
	replaced, extras := listOf(data["replaced_items"]), listOf(data["extra_items"])
	for i, e := range extras {
		row := copyRow(e)
		row["price"] = moneyIfAny(row["amount_minor_units"], money)
		extras[i] = row
	}
	out["replaced_items"], out["replaced_item_count"] = replaced, len(replaced)
	out["extra_items"], out["extra_item_count"] = extras, len(extras)
	// What is paid back is the refunded items less the items added with
	// a price (#335); the *_due values and still_to_pay are empty when
	// there is none, for a template's {{#…}} block.
	out["refund_total"] = money(data["refund_total_minor_units"])
	out["refund_due"] = moneyIfAny(data["refund_total_minor_units"], money)
	out["refunded_total"] = money(data["refunded_total_minor_units"])
	out["added_total"] = money(data["added_total_minor_units"])
	out["added_due"] = moneyIfAny(data["added_total_minor_units"], money)
	out["still_to_pay"] = moneyIfAny(data["still_to_pay_minor_units"], money)
	if _, ok := data["staff_note"]; !ok {
		out["staff_note"] = ""
	}
	return out
}

// moneyIfAny is v as money, or "" when it is not above 0.
func moneyIfAny(v any, money func(any) string) string {
	if intOf(v) <= 0 {
		return ""
	}
	return money(v)
}

// listOf is a payload list ([]any after JSON, or rows built in Go).
func listOf(v any) []any {
	switch l := v.(type) {
	case []any:
		return append([]any{}, l...)
	case []map[string]any:
		out := make([]any, len(l))
		for i, r := range l {
			out[i] = r
		}
		return out
	}
	return []any{}
}

func copyRow(v any) map[string]any {
	out := map[string]any{}
	if m, ok := v.(map[string]any); ok {
		for k, x := range m {
			out[k] = x
		}
	}
	return out
}

// intOf is a payload number: float64 after JSON, an int when built in Go.
func intOf(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

func joinNonEmpty(sep string, parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}
