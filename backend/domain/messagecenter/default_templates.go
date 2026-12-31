package messagecenter

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// Keys of the built-in default templates (MessageTemplate.DefaultKey).
const (
	DefaultOrderConfirmation = "order_confirmation"
	DefaultOrderStatus       = "order_status"
	DefaultOrderShipped      = "order_shipped"
	// The other parcel messages (#343), one per shipment stage;
	// DefaultOrderShipped is the "with the carrier" one.
	DefaultShipmentLabelCreated   = "shipment_label_created"
	DefaultShipmentOutForDelivery = "shipment_out_for_delivery"
	DefaultShipmentPickupReady    = "shipment_pickup_ready"
	DefaultShipmentDelivered      = "shipment_delivered"
	DefaultShipmentProblem        = "shipment_problem"
	DefaultRefundIssued           = "refund_issued"
	DefaultRefundReview           = "refund_review"
	// The staff stock alerts (#341).
	DefaultProductStockLow    = "product_stock_low"
	DefaultProductStockOut    = "product_stock_out"
	DefaultStockCloseToExpiry = "stock_close_to_expiry"
	// The packing changes messages (#297), one per change_kind.
	DefaultItemRefunded          = "item_refunded"
	DefaultItemReplaced          = "item_replaced"
	DefaultItemsRefundedReplaced = "items_refunded_replaced"
)

// DefaultTemplate is a ready-made template a tenant can start from and then
// customize; TriggerSubject is the trigger it is written for (its
// variables, and the rule it belongs in).
type DefaultTemplate struct {
	Key            string
	TriggerSubject string
	// Description says in one line what the message is and when it goes.
	Description string
	Template    MessageTemplate
	// Rule is the automation rule a tenant gets with the template: on,
	// email only, and for customer messages skipping marketplace orders.
	// None when SentWith is set.
	Rule AutomationRule
	// SentWith names what sends the template itself (SentWithInvoices):
	// it comes without a rule (#409).
	SentWith string
}

// marketplaceSources email their own customers; default customer rules
// skip their orders so nobody gets the same message twice.
var marketplaceSources = []string{"woocommerce", "bol"}

func skipMarketplaces(extra ...Condition) []Condition {
	out := make([]Condition, 0, len(marketplaceSources)+len(extra))
	for _, s := range marketplaceSources {
		out = append(out, Condition{Field: "order_source", Operator: OperatorNeq, Value: s})
	}
	return append(out, extra...)
}

// notToldByChannel leaves out a refund of an order whose sales channel
// tells the customer about it itself (#342).
func notToldByChannel() []Condition {
	return []Condition{{Field: "channel_tells_refund", Operator: OperatorEq, Value: false}}
}

func defaultRule(name, trigger string, conditions []Condition) AutomationRule {
	email := messaging.ChannelEmail
	return AutomationRule{
		Name: name, TriggerSubject: trigger, Conditions: conditions, ChannelOverride: &email,
		ExtraRecipients: []string{}, Enabled: true,
	}
}

type defaultSpec struct {
	key        string
	trigger    string
	conditions []Condition
	category   Category
	content    func(l layoutTexts) string
	texts      func(d defaultTexts) messageTexts
	// parcel: a parcel message (#343): its rule sends the way each
	// customer chose (email, WhatsApp or both), not email only.
	parcel bool
	// off: its rule starts switched off.
	off bool
}

// atStage is a parcel message's conditions: the stage, and not when the
// order's sales channel tells the customer itself.
func atStage(stage string) []Condition {
	return []Condition{
		{Field: "channel_tells_customer", Operator: OperatorEq, Value: false},
		{Field: "stage", Operator: OperatorEq, Value: stage},
	}
}

func parcelSpec(key, stage string, content func(l layoutTexts) string, texts func(d defaultTexts) messageTexts, off bool) defaultSpec {
	return defaultSpec{key: key, trigger: TriggerShipmentStage, conditions: atStage(stage), category: CategoryTracking,
		content: content, texts: texts, parcel: true, off: off}
}

func trackingAndAddress(l layoutTexts) string { return trackingBlock(l) + shippingAddressBlock(l) }

var defaultSpecs = []defaultSpec{
	{DefaultOrderConfirmation, "storefront.order.placed", skipMarketplaces(), CategoryPurchase,
		func(l layoutTexts) string { return orderItemsBlock(l) + shippingAddressBlock(l) },
		func(d defaultTexts) messageTexts { return d.orderConfirmation }, false, false},
	{DefaultOrderStatus, "oms.sales_order.status_changed", skipMarketplaces(), CategoryOrderStatus,
		orderItemsBlock,
		func(d defaultTexts) messageTexts { return d.orderStatus }, false, false},
	// The parcel messages, once per shipment and stage (#343). "Label
	// created" starts off: the carrier usually has the parcel within hours.
	parcelSpec(DefaultShipmentLabelCreated, "label_created", trackingAndAddress,
		func(d defaultTexts) messageTexts { return d.shipment.labelCreated }, true),
	parcelSpec(DefaultOrderShipped, "with_carrier",
		func(l layoutTexts) string {
			return deliveryBlock(l) + trackingBlock(l) + shippingAddressBlock(l) + orderItemsBlock(l)
		},
		func(d defaultTexts) messageTexts { return d.orderShipped }, false),
	parcelSpec(DefaultShipmentOutForDelivery, "out_for_delivery",
		func(l layoutTexts) string { return deliveryBlock(l) + trackingAndAddress(l) },
		func(d defaultTexts) messageTexts { return d.shipment.outForDelivery }, false),
	parcelSpec(DefaultShipmentPickupReady, "pickup_ready",
		func(l layoutTexts) string { return pickupBlock(l) + trackingBlock(l) },
		func(d defaultTexts) messageTexts { return d.shipment.pickupReady }, false),
	parcelSpec(DefaultShipmentDelivered, "delivered", trackingBlock,
		func(d defaultTexts) messageTexts { return d.shipment.delivered }, false),
	parcelSpec(DefaultShipmentProblem, "problem", trackingBlock,
		func(d defaultTexts) messageTexts { return d.shipment.problem }, false),
	// The refund messages (#342) leave out the orders whose channel tells
	// the customer itself: Bol always, WooCommerce until the shop switches
	// its refund messages on.
	{DefaultRefundIssued, "payments.refund.issued", notToldByChannel(), CategoryPurchase,
		func(l layoutTexts) string { return refundItemBlock() + refundLeftBlock(l) },
		func(d defaultTexts) messageTexts { return d.refund.issued }, false, false},
	{DefaultRefundReview, "payments.refund.manual_review_required", notToldByChannel(), CategoryPurchase,
		func(layoutTexts) string { return refundItemBlock() },
		func(d defaultTexts) messageTexts { return d.refund.review }, false, false},
	// The packing changes messages do not skip marketplace orders: the
	// channel does not know what packing changed, so nobody else tells
	// the customer. Bol orders have the message off by default when
	// packing finishes instead.
	{DefaultItemRefunded, TriggerItemsChanged, changeKind(ChangeKindRefund), CategoryOrderStatus,
		func(l layoutTexts) string { return refundedItemsBlock(l) + extraItemsBlock(l) + staffNoteBlock() },
		func(d defaultTexts) messageTexts { return d.changes.refunded }, false, false},
	{DefaultItemReplaced, TriggerItemsChanged, changeKind(ChangeKindReplacement), CategoryOrderStatus,
		func(l layoutTexts) string { return replacedItemsBlock(l) + extraItemsBlock(l) + staffNoteBlock() },
		func(d defaultTexts) messageTexts { return d.changes.replaced }, false, false},
	{DefaultItemsRefundedReplaced, TriggerItemsChanged, changeKind(ChangeKindBoth), CategoryOrderStatus,
		func(l layoutTexts) string {
			return replacedItemsBlock(l) + refundedItemsBlock(l) + extraItemsBlock(l) + staffNoteBlock()
		},
		func(d defaultTexts) messageTexts { return d.changes.both }, false, false},
}

func changeKind(kind string) []Condition {
	return []Condition{{Field: "change_kind", Operator: OperatorEq, Value: kind}}
}

// DefaultTemplates is every built-in default in lang (English when unset
// or unknown), in the order a gallery shows them. Each template's words
// are in lang (its TextLanguage), with the other languages' built-in
// words as its translations (#297 part 4).
func DefaultTemplates(lang locale.Locale) []DefaultTemplate {
	if !lang.Valid() {
		lang = locale.English
	}
	out := defaultTemplatesIn(lang)
	others := map[locale.Locale][]DefaultTemplate{}
	for _, l := range Languages {
		if l != lang {
			others[l] = defaultTemplatesIn(l)
		}
	}
	for i := range out {
		tpl := &out[i].Template
		tpl.TextLanguage, tpl.Translations = lang, map[locale.Locale]TemplateText{}
		for l, defaults := range others {
			tpl.Translations[l] = defaults[i].Template.Text()
		}
	}
	return out
}

// TranslationsFillKey is the once-per-shop step that gives the built-in
// templates a shop never edited their words in the other languages
// (#297 part 4) -- recorded as given like a default's key.
const TranslationsFillKey = "translations:2026-12"

// IsUnedited reports whether t's own words are still the built-in words of
// its default in some language (and which): no word changed, no visual
// design of its own.
func (t MessageTemplate) IsUnedited() (locale.Locale, bool) {
	if t.DefaultKey == "" || len(t.Design) > 0 {
		return "", false
	}
	own := t.Text()
	for _, l := range Languages {
		builtIn, ok := DefaultTexts(t.DefaultKey)[l]
		if ok && builtIn.Subject == own.Subject && builtIn.Body == own.Body && builtIn.TextBody == own.TextBody {
			return l, true
		}
	}
	return "", false
}

// DefaultTexts is the built-in words of default key in every language.
func DefaultTexts(key string) map[locale.Locale]TemplateText {
	out := map[locale.Locale]TemplateText{}
	for _, l := range Languages {
		for _, d := range defaultTemplatesIn(l) {
			if d.Key == key {
				out[l] = d.Template.Text()
			}
		}
	}
	return out
}

// defaultTemplatesIn is every built-in default in lang, words in lang only.
func defaultTemplatesIn(lang locale.Locale) []DefaultTemplate {
	texts, ok := defaultTextsByLocale[lang]
	if !ok {
		texts = defaultTextsByLocale[locale.English]
	}
	changes, ok := itemsChangedTextsByLocale[lang]
	if !ok {
		changes = itemsChangedTextsByLocale[locale.English]
	}
	texts.changes, texts.layout.changes = changes, changes.labels
	shipment, ok := shipmentTextsByLocale[lang]
	if !ok {
		shipment = shipmentTextsByLocale[locale.English]
	}
	texts.shipment = shipment
	refund, ok := refundTextsByLocale[lang]
	if !ok {
		refund = refundTextsByLocale[locale.English]
	}
	texts.refund, texts.layout.refund = refund, refund.labels
	out := make([]DefaultTemplate, 0, len(defaultSpecs)+len(selfSentEmails)+1)
	for _, s := range defaultSpecs {
		m := s.texts(texts)
		rule := defaultRule(m.name, s.trigger, s.conditions)
		if s.parcel {
			rule.ChannelOverride = nil
		}
		rule.Enabled = !s.off
		out = append(out, DefaultTemplate{Key: s.key, TriggerSubject: s.trigger, Description: m.description,
			Rule: rule, Template: MessageTemplate{
				Name: m.name, Category: s.category,
				Channels: []messaging.Channel{messaging.ChannelEmail, messaging.ChannelWhatsApp},
				Subject:  m.subject, Body: emailLayout(texts.layout, heading(m.heading)+paragraph(m.intro)+s.content(texts.layout)),
				TextBody: m.text, DefaultKey: s.key, Enabled: true,
			}})
	}
	out = append(out, documentDefaults(lang, texts.layout)...)
	out = append(out, accountDefaults(lang, texts.layout)...)
	out = append(out, supplierIssueDefaults(lang, texts.layout)...)
	out = append(out, staffNotificationDefaults(lang, texts.layout)...)
	out = append(out, defaultStockAlerts(lang)...)
	stock := DefaultStockExpiry(lang)
	return append(out, DefaultTemplate{
		Key: DefaultStockCloseToExpiry, TriggerSubject: TriggerStockCloseToExpiry, Description: texts.stockDescription,
		Template: stock.Template, Rule: defaultRule(stock.Template.Name, TriggerStockCloseToExpiry, nil),
	})
}

// DefaultTemplateFor is the built-in default key in lang.
func DefaultTemplateFor(key string, lang locale.Locale) (DefaultTemplate, bool) {
	for _, d := range DefaultTemplates(lang) {
		if d.Key == key {
			return d, true
		}
	}
	return DefaultTemplate{}, false
}

// --- email building blocks: table layout + inline styles, so the defaults
// render the same in mail clients and open as editable blocks in the
// visual editor. Loops use data-each (see textrender.ExpandEach).

const (
	cellStyle  = "padding:8px 0;border-bottom:1px solid #eeeeee"
	labelStyle = "margin:0 0 4px;font-size:12px;color:#777777;text-transform:uppercase;letter-spacing:0.5px"
)

// logoImage is the shop's logo next to its name in the header (#387), at
// a fixed height, only when it has one; the name is its alt text.
const logoImage = `{{#store_logo_url}}<img src="{{store_logo_url}}" alt="{{store_name}}" height="40" style="height:40px;width:auto;max-width:200px;border:0;vertical-align:middle;margin-right:12px">{{/store_logo_url}}`

// emailLayout is every built-in customer email's frame: the header in the
// shop's main colour (brand_color, text in brand_text_color) with its logo
// and name, the content, the footer with its details.
func emailLayout(l layoutTexts, content string) string {
	return `<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background-color:#f4f4f5;padding:24px 0;font-family:Arial,Helvetica,sans-serif">
<tr><td align="center">
<table role="presentation" width="600" cellpadding="0" cellspacing="0" style="max-width:600px;width:100%;background-color:#ffffff;border-radius:8px">
<tr><td style="background-color:{{brand_color}};color:{{brand_text_color}};padding:20px 24px;font-size:20px;font-weight:bold;border-radius:8px 8px 0 0">` + logoImage + `{{store_name}}</td></tr>
<tr><td style="padding:24px;color:#222222;font-size:14px;line-height:1.5">
<p style="margin:0 0 12px">` + l.greeting + `</p>
` + content + `
</td></tr>
<tr><td style="padding:16px 24px;background-color:#fafafa;color:#777777;font-size:12px;text-align:center;border-radius:0 0 8px 8px">{{store_name}}{{#store_address}} · {{store_address}}{{/store_address}}<br>{{#store_email}}<a href="mailto:{{store_email}}" style="color:#777777">{{store_email}}</a>{{/store_email}}{{#store_phone}} · {{store_phone}}{{/store_phone}}</td></tr>
</table>
</td></tr>
</table>`
}

func heading(text string) string {
	return `<h1 style="margin:0 0 12px;font-size:20px;color:#111111">` + text + "</h1>\n"
}

func paragraph(text string) string {
	return `<p style="margin:0 0 16px">` + text + "</p>\n"
}

func orderItemsBlock(l layoutTexts) string {
	totalRow := func(label, value, extra string) string {
		return `<tr><td colspan="2" style="padding:4px 0;text-align:right` + extra + `">` + label + `</td><td style="padding:4px 0;text-align:right` + extra + `">` + value + "</td></tr>\n"
	}
	return `<p style="` + labelStyle + `">` + l.order + ` #{{order_number}} · {{order_date}}</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;margin:0 0 16px">
<tr><th style="` + cellStyle + `;text-align:left">` + l.product + `</th><th style="` + cellStyle + `;text-align:right">` + l.quantity + `</th><th style="` + cellStyle + `;text-align:right">` + l.total + `</th></tr>
<tr data-each="items"><td style="` + cellStyle + `">{{name}}</td><td style="` + cellStyle + `;text-align:right">{{quantity}}</td><td style="` + cellStyle + `;text-align:right">{{total}}</td></tr>
` + totalRow(l.subtotal, "{{subtotal}}", "") + totalRow(l.shipping, "{{shipping_total}}", "") +
		totalRow(l.orderTotal, "{{order_total}}", ";font-weight:bold;font-size:16px") + "</table>\n"
}

func shippingAddressBlock(l layoutTexts) string {
	return `{{#shipping_address}}<p style="` + labelStyle + `">` + l.shippingTo + `</p>
<p style="margin:0 0 16px">{{shipping_name}}<br>{{shipping_address}}</p>{{/shipping_address}}
`
}

// pickupBlock is the email's pickup point (#407), only when the carrier
// named it: without it the email is as before.
func pickupBlock(l layoutTexts) string {
	return `{{#pickup_name}}<p style="margin:0 0 16px"><strong>{{pickup_name}}</strong><br>{{pickup_address}}<br><a href="{{pickup_map_url}}" style="color:#555555">` + l.pickupMap + `</a></p>
{{/pickup_name}}`
}

func trackingBlock(l layoutTexts) string {
	return `{{#tracking_url}}<p style="margin:0 0 16px"><a href="{{tracking_url}}" style="display:inline-block;background-color:{{brand_color}};color:{{brand_text_color}};text-decoration:none;padding:10px 18px;border-radius:6px;font-weight:bold">` + l.track + `</a></p>{{/tracking_url}}
{{#tracking_barcode}}<p style="margin:0 0 16px;color:#555555">{{carrier}} · {{tracking_barcode}}</p>{{/tracking_barcode}}
`
}

// refundItemBlock is a refund's item and amount, when the item is known
// (#342).
func refundItemBlock() string {
	return `{{#item_name}}<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;margin:0 0 16px">
<tr><td style="` + cellStyle + `">{{quantity}} × {{item_name}}</td><td style="` + cellStyle + `;text-align:right">{{refund_amount}}</td></tr>
</table>{{/item_name}}
`
}

// refundLeftBlock is what is left of the order after a refund -- nothing
// when it is refunded in full -- and the credit note's line when one goes
// with the email (#342).
func refundLeftBlock(l layoutTexts) string {
	return `{{^refund_full}}{{#remaining_total}}<p style="margin:0 0 16px">` + l.refund.remaining + `: <strong>{{remaining_total}}</strong></p>{{/remaining_total}}{{/refund_full}}
{{#credit_note_number}}<p style="margin:0 0 16px;color:#555555">` + l.refund.creditNote + `</p>{{/credit_note_number}}
`
}

// refundedItemsBlock lists what will be refunded, the items added with a
// price taken off it, the total and what is still to pay (#335); the
// internal reason is left out.
func refundedItemsBlock(l layoutTexts) string {
	return `{{#refunded_item_count}}<p style="` + labelStyle + `">` + l.changes.refunded + `</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;margin:0 0 16px">
<tr data-each="refunded_items"><td style="` + cellStyle + `">{{quantity}} × {{name}}</td><td style="` + cellStyle + `;text-align:right">{{amount}}</td></tr>
{{#added_due}}<tr><td style="padding:4px 0;text-align:right">` + l.changes.added + `</td><td style="padding:4px 0;text-align:right">-{{added_total}}</td></tr>{{/added_due}}
<tr><td style="padding:4px 0;text-align:right;font-weight:bold">` + l.changes.refundTotal + `</td><td style="padding:4px 0;text-align:right;font-weight:bold">{{refund_total}}</td></tr>
{{#still_to_pay}}<tr><td style="padding:4px 0;text-align:right;font-weight:bold">` + l.changes.stillToPay + `</td><td style="padding:4px 0;text-align:right;font-weight:bold">{{still_to_pay}}</td></tr>{{/still_to_pay}}
</table>{{/refunded_item_count}}
`
}

func replacedItemsBlock(l layoutTexts) string {
	return `{{#replaced_item_count}}<p style="` + labelStyle + `">` + l.changes.replaced + `</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;margin:0 0 16px">
<tr data-each="replaced_items"><td style="` + cellStyle + `"><s style="color:#777777">{{original_quantity}} × {{original_name}}</s></td><td style="` + cellStyle + `;text-align:right">{{new_quantity}} × {{new_name}}</td></tr>
</table>{{/replaced_item_count}}
`
}

func extraItemsBlock(l layoutTexts) string {
	return `{{#extra_item_count}}<p style="` + labelStyle + `">` + l.changes.extras + `</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px;margin:0 0 16px">
<tr data-each="extra_items"><td style="` + cellStyle + `">{{quantity}} × {{name}}</td><td style="` + cellStyle + `;text-align:right">{{price}}</td></tr>
</table>{{/extra_item_count}}
`
}

func staffNoteBlock() string {
	return `{{#staff_note}}<p style="margin:0 0 16px;padding:12px;background-color:#f4f4f5;border-radius:6px">{{staff_note}}</p>{{/staff_note}}
`
}

// joinLines keeps the WhatsApp/SMS texts readable in source.
func joinLines(lines ...string) string { return strings.Join(lines, "\n") }
