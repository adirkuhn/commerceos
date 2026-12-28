package oms

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// What packing tells the customer about the items it refunded or replaced
// (#297 part 2): CompletePackingUseCase raises oms.sales_order.items_changed
// from what it really applied, and the Message Center's automation sends
// the shop's template for it -- after packing finished, never holding it up.

// ErrCustomerNoteTooLong: staff's note is longer than MaxCustomerNote.
var ErrCustomerNoteTooLong = errs.New("PACKING_CUSTOMER_NOTE_TOO_LONG", "the note to the customer is too long")

// ErrNoPackingCustomerMessage: the order has no finished packing that
// refunded or replaced items, so there is no message to send again.
var ErrNoPackingCustomerMessage = errs.New("PACKING_CUSTOMER_MESSAGE_NONE", "packing changed nothing to tell the customer about")

// CustomerMessageChoice is staff's choice on the review screen: Send nil
// takes the default (on, off for Bol orders -- see NotifyCustomerByDefault).
type CustomerMessageChoice struct {
	Send *bool
	Note string
	// Language is the language staff chose for the message ("" none:
	// the customer's, the order's, the shop's); RememberLanguage makes it
	// the customer's language from now on (#297 part 4).
	Language         locale.Locale
	RememberLanguage bool
}

// ErrCustomerMessageLanguageInvalid: a language CommerceOS does not speak.
var ErrCustomerMessageLanguageInvalid = errs.New("PACKING_CUSTOMER_MESSAGE_LANGUAGE_INVALID", "the message's language is en, nl or pt-BR")

func validMessageLanguage(l locale.Locale) error {
	if l != "" && !l.Valid() {
		return ErrCustomerMessageLanguageInvalid
	}
	return nil
}

// NotifyCustomerByDefault: the message is on unless the order came from
// Bol, which has its own rules for contacting its customers.
func NotifyCustomerByDefault(origin integrationsDomain.Origin) bool {
	return origin != integrationsDomain.OriginBol
}

func validCustomerNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > omsDomain.MaxCustomerNote {
		return "", ErrCustomerNoteTooLong
	}
	return note, nil
}

// customerMessageStore is omsDomain.PackingCustomerMessageRepository.
type customerMessageStore interface {
	SaveCustomerMessage(ctx context.Context, sessionID string, notify bool, note string, language locale.Locale) error
}

// skuNameFinder names the products packing put in instead.
type skuNameFinder interface {
	NameOf(ctx context.Context, skuID string) (string, error)
}

// CustomerMessageDeps is what the packing customer message needs.
type CustomerMessageDeps struct {
	Sessions customerMessageStore
	Origins  originFinder
	Names    skuNameFinder
	// Prices prices the items added with a price, which come off the
	// refund (#335); nil prices them at unit price × quantity.
	Prices addedItemPricer
}

// SKUNames names a SKU by its product and variant -- what the customer
// knows it as; "" for a SKU deleted since.
type SKUNames struct {
	SKUs     skuFinderForPickingImages
	Variants variantFinderForPickScanResolve
	Products productFinderForPickScanResolve
}

func (n SKUNames) NameOf(ctx context.Context, skuID string) (string, error) {
	sku, err := n.SKUs.FindByID(ctx, skuID)
	if errors.Is(err, pmsDomain.ErrSKUNotFound) || (err == nil && sku == nil) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	variant, err := n.Variants.FindByID(ctx, sku.VariantID)
	if err != nil {
		return "", err
	}
	product, err := n.Products.FindByID(ctx, variant.ProductID)
	if err != nil {
		return "", err
	}
	if variant.Name != "" && variant.Name != product.Name {
		return product.Name + " — " + variant.Name, nil
	}
	return product.Name, nil
}

// summarizeForCustomer is what changes do to the order for the customer,
// with the products named and the items added with a price priced (in the
// caller's transaction).
func summarizeForCustomer(ctx context.Context, names skuNameFinder, prices addedItemPricer, changes []omsDomain.StagedChange, lines []omsDomain.SalesOrderLineItem, shippedWithout func(string) bool) (omsDomain.ItemsChanged, error) {
	named := map[string]string{}
	if names != nil {
		for _, c := range changes {
			if c.Action == omsDomain.ChangeRefund {
				continue
			}
			if _, ok := named[c.SKUID]; ok {
				continue
			}
			n, err := names.NameOf(ctx, c.SKUID)
			if err != nil {
				return omsDomain.ItemsChanged{}, err
			}
			named[c.SKUID] = n
		}
	}
	added, err := addedAmounts(ctx, prices, changes)
	if err != nil {
		return omsDomain.ItemsChanged{}, err
	}
	return omsDomain.SummarizeItemsChanged(changes, lines, shippedWithout, func(id string) string { return named[id] }, added), nil
}

// messageLanguage is the language of a packing changes message: the one
// staff chose ("" none), and whether it is the customer's from now on.
type messageLanguage struct {
	language locale.Locale
	remember bool
}

// itemsChangedData is oms.sales_order.items_changed's data: everything the
// message lists. messageKey names the message (the session, or a new key
// for send again).
func itemsChangedData(order *omsDomain.SalesOrder, sessionID, messageKey string, resend bool, c omsDomain.ItemsChanged, note string, lang messageLanguage) eventrecord.Data {
	refunded := make([]map[string]any, len(c.Refunded))
	for i, r := range c.Refunded {
		refunded[i] = map[string]any{"line_item_id": r.LineItemID, "name": r.Name, "quantity": r.Quantity, "amount_minor_units": r.AmountMinorUnits, "reason": r.Reason}
	}
	replaced := make([]map[string]any, len(c.Replaced))
	for i, r := range c.Replaced {
		replaced[i] = map[string]any{"line_item_id": r.LineItemID, "original_name": r.OriginalName, "original_quantity": r.OriginalQuantity,
			"new_sku_id": r.NewSKUID, "new_name": r.NewName, "new_quantity": r.NewQuantity}
	}
	extras := make([]map[string]any, len(c.Extras))
	for i, e := range c.Extras {
		extras[i] = map[string]any{"name": e.Name, "quantity": e.Quantity, "free": e.Free,
			"unit_price_minor_units": e.UnitPriceMinor, "amount_minor_units": e.AmountMinor}
	}
	data := eventrecord.Data{
		"sales_order_id": order.ID, "packing_session_id": sessionID, "message_key": messageKey, "resend": resend,
		"change_kind": string(c.Kind()), "currency_code": order.CurrencyCode,
		"refunded_items": refunded, "replaced_items": replaced, "extra_items": extras,
		"refund_total_minor_units": c.RefundTotal(), "refunded_total_minor_units": c.Money.RefundedMinor,
		"added_total_minor_units": c.Money.AddedMinor, "still_to_pay_minor_units": c.Money.OwedMinor, "staff_note": note,
	}
	if lang.language != "" {
		data["message_language"] = string(lang.language)
		if lang.remember && order.CustomerID != nil {
			data["remember_language"], data["customer_id"] = true, *order.CustomerID
		}
	}
	return data
}
