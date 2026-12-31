package messagecenter

import "github.com/adirkuhn/commerceos/domain/notifications"

// VariableType says how a template uses a variable.
type VariableType string

const (
	// VariableText is printed as {{name}}.
	VariableText VariableType = "text"
	// VariableList is repeated with {{#name}}...{{/name}}; Fields are what
	// each repetition offers.
	VariableList VariableType = "list"
)

// Variable is one value a trigger's templates can use. Example is what
// previews show (and documents the shape).
type Variable struct {
	Name    string
	Type    VariableType
	Example any
	Fields  []Variable
}

// Trigger is a domain event an AutomationRule can fire on: who its messages
// go to, where its order is (OrderIDField, "" when it has none -- the
// payload field holding the sales order id, whose details the engine then
// loads), and every variable its templates can use.
type Trigger struct {
	Subject      string
	Audience     Audience
	OrderIDField string
	// EventVariables are the event's own payload fields; Variables adds the
	// store's, and the order's when there is one.
	EventVariables []Variable
	// MessageKeyField names the payload field (an EntityAction's data
	// field) that says which message an event asks for, "" for none: two
	// events with the same key -- a finish retried, an event raised
	// twice -- send one message, where events are otherwise told apart by
	// their id. A "send again" gives a new key.
	MessageKeyField string
	// ShipmentIDField names the payload field holding the shipment the
	// message is about, "" for the order's newest active one: an order
	// with two parcels tells each its own barcode and link (#343).
	ShipmentIDField string
	// Tracking marks a message about the customer's shipment: it goes the
	// way the customer chose (customers.Customer.TrackingRoute, #344).
	// Order, invoice and refund messages are not tracking messages.
	Tracking bool
	// SentWith names what sends its messages itself (SentWithInvoices),
	// "" for an event an AutomationRule fires on (#409).
	SentWith string
}

// Variables lists everything this trigger's templates can use.
func (t Trigger) Variables() []Variable {
	out := append([]Variable{}, StoreVariables...)
	if t.OrderIDField != "" {
		out = append(out, OrderVariables...)
	}
	return append(out, t.EventVariables...)
}

// SampleData is example data for every variable -- what template previews
// render.
func (t Trigger) SampleData() map[string]any {
	data := map[string]any{}
	for _, v := range t.Variables() {
		data[v.Name] = sampleValue(v)
	}
	return data
}

func sampleValue(v Variable) any {
	if v.Type != VariableList {
		return v.Example
	}
	row := map[string]any{}
	for _, f := range v.Fields {
		row[f.Name] = f.Example
	}
	return []any{row, row}
}

// TriggerShipmentStage is a parcel reaching a stage of its journey, once
// per shipment and stage (#343) -- see domain/events.ShipmentStageReached.
const TriggerShipmentStage = "shipping.shipment.stage_reached"

// TriggerItemsChanged is an order's refunded and replaced items, told to
// the customer once packing finished (#297) -- see
// domain/events.SalesOrderItemsChanged.
const TriggerItemsChanged = "oms.sales_order.items_changed"

// Values of the items-changed trigger's change_kind.
const (
	ChangeKindRefund      = "refund"
	ChangeKindReplacement = "replacement"
	ChangeKindBoth        = "both"
)

// TriggerStockCloseToExpiry is the daily stock-close-to-expiry report (one
// event per report window) -- see domain/events.StockCloseToExpiryReported.
const TriggerStockCloseToExpiry = "inventory.stock.close_to_expiry_reported"

// AudienceKind is who a trigger's messages go to by default.
type AudienceKind string

const (
	// AudienceCustomer: the customer of the trigger's sales order (the
	// order's billing contact for a guest order); nobody when the trigger
	// has no order.
	AudienceCustomer AudienceKind = "customer"
	// AudienceStaff: the tenant's own team -- the notification email
	// recipients of Audience.StaffCategory, when that category's email
	// toggle is on.
	AudienceStaff AudienceKind = "staff"
)

// Audience is who a trigger's messages go to, before a rule's
// ExtraRecipients are added.
type Audience struct {
	Kind AudienceKind
	// StaffCategory is the notification category (see
	// domain/notifications.Category) whose email recipients an
	// AudienceStaff trigger goes to.
	StaffCategory string
}

func stockAlertVariables(quantity int) []Variable {
	return []Variable{text("product_name", "Pão de queijo 400g"), text("sku", "PQ-400"), text("image_url", "https://placehold.co/112x112/png"),
		text("quantity", quantity), text("threshold", 10), text("product_url", "https://admin.example.com/products/…")}
}

func text(name string, example any) Variable {
	return Variable{Name: name, Type: VariableText, Example: example}
}

// StoreVariables are available to every trigger.
var StoreVariables = []Variable{
	text("store_name", "Example Shop"),
	text("store_email", "hello@example.com"),
	text("store_phone", "+31 20 123 4567"),
	text("store_address", "Damrak 1, 1012 LG Amsterdam, NL"),
	// The shop's email look (#387): its main colour, the text colour that
	// reads on it, and its logo's address ("" without one).
	text("brand_color", DefaultBrandColor),
	text("brand_text_color", "#ffffff"),
	text("store_logo_url", ""),
}

// OrderVariables are available to every trigger with an order.
var OrderVariables = []Variable{
	text("customer_name", "Ana"),
	text("customer_first_name", "Ana"),
	text("customer_last_name", "Souza"),
	text("customer_email", "ana@example.com"),
	text("order_number", "1001"),
	text("order_date", "10/10/2026"),
	text("order_status", "processing"),
	text("order_source", "internal"),
	text("order_status_label", "Processing"),
	{Name: "items", Type: VariableList, Fields: []Variable{
		text("name", "Pão de queijo 400g"),
		text("sku", "PQ-400"),
		text("quantity", 2),
		text("unit_price", "€ 4,99"),
		text("total", "€ 9,98"),
	}},
	text("item_count", 2),
	text("subtotal", "€ 9,98"),
	text("shipping_total", "€ 4,95"),
	text("discount_total", "€ 0,00"),
	text("tax_total", "€ 1,73"),
	text("order_total", "€ 14,93"),
	text("shipping_name", "Ana Souza"),
	text("shipping_address", "Kalverstraat 10, 1012 PA Amsterdam, NL"),
	text("shipping_method", "standard"),
	text("payment_method", "iDEAL"),
	text("customer_note", ""),
	text("carrier", "PostNL"),
	text("tracking_barcode", "3SABCD1234567"),
	text("tracking_url", "https://jouw.postnl.nl/track-and-trace/3SABCD1234567"),
}

// Triggers is every domain event an AutomationRule can fire on.
var Triggers = []Trigger{
	{Subject: "storefront.order.placed", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id"},
	{Subject: "oms.sales_order.created", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "entity_id",
		EventVariables: []Variable{text("source", "woocommerce")}},
	{Subject: "oms.sales_order.status_changed", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id"},
	{Subject: "shipping.shipment.fulfillment_signal", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id", Tracking: true,
		EventVariables: []Variable{text("kind", "shipment_status"), text("status_code", 8), text("status_main", "delivered")}},
	{Subject: TriggerShipmentStage, Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id", ShipmentIDField: "entity_id",
		MessageKeyField: "message_key", Tracking: true,
		EventVariables: []Variable{text("stage", "delivered"), text("status_code", 7), text("status_main", "delivered"),
			// channel_tells_customer: the order's sales channel tells the
			// customer about the parcel itself (TrackingSettings).
			text("channel_tells_customer", false),
			// #387: when the carrier expects the parcel, in the delivery
			// address's time zone and the message's language; all empty
			// when unknown, ended or after the round (delivered, pickup,
			// problem). delivery_date only when it is not today;
			// delivery_today (#406) true only when the window is today.
			text("delivery_date", ""), text("delivery_from", "17:15"), text("delivery_until", "19:45"),
			text("delivery_today", true),
			// #407: the pickup point, at "pickup_ready" only and when the
			// carrier named it with a full address; empty otherwise.
			text("pickup_name", ""), text("pickup_address", ""), text("pickup_map_url", "")}},
	// The refund messages (#342): one per refund (MessageKeyField), so the
	// same refund told again -- a retry, an event delivered twice -- sends
	// nothing. refund_full is true once the whole order is paid back;
	// credit_note_number is set when the refund's credit note is issued
	// (its PDF goes with the email).
	{Subject: "payments.refund.issued", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id", MessageKeyField: "refund_id",
		EventVariables: []Variable{text("item_name", "Pão de queijo 400g"), text("quantity", 1), text("refund_amount", "€ 4,99"),
			text("refunded_total", "€ 4,99"), text("remaining_total", "€ 27,71"), text("refund_full", false),
			text("credit_note_number", "CN-2026-0007"), text("channel_tells_refund", false)}},
	{Subject: "payments.refund.manual_review_required", Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "sales_order_id", MessageKeyField: "refund_id",
		EventVariables: []Variable{text("item_name", "Pão de queijo 400g"), text("quantity", 1), text("refund_amount", "€ 4,99"),
			text("channel_tells_refund", false)}},
	{Subject: TriggerItemsChanged, Audience: Audience{Kind: AudienceCustomer}, OrderIDField: "entity_id", MessageKeyField: "message_key",
		EventVariables: []Variable{
			text("change_kind", ChangeKindBoth),
			{Name: "refunded_items", Type: VariableList, Fields: []Variable{
				text("name", "Pão de queijo 400g"), text("quantity", 1), text("amount", "€ 4,99"), text("reason", "no stock"),
			}},
			text("refunded_item_count", 1),
			{Name: "replaced_items", Type: VariableList, Fields: []Variable{
				text("original_name", "Goiabada 300g"), text("original_quantity", 1), text("new_name", "Goiabada 500g"), text("new_quantity", 1),
			}},
			text("replaced_item_count", 1),
			{Name: "extra_items", Type: VariableList, Fields: []Variable{text("name", "Brigadeiro"), text("quantity", 1), text("price", "€ 2,50")}},
			text("extra_item_count", 1),
			// #335: refund_total is what is paid back -- the refunded
			// items (refunded_total) less the items added with a price
			// (added_total). refund_due, added_due and still_to_pay are
			// empty when there is none.
			text("refund_total", "€ 2,49"),
			text("refund_due", "€ 2,49"),
			text("refunded_total", "€ 4,99"),
			text("added_total", "€ 2,50"),
			text("added_due", "€ 2,50"),
			text("still_to_pay", ""),
			text("staff_note", "Sorry, we ran out this morning."),
		}},
	{Subject: TriggerStockCloseToExpiry, Audience: Audience{Kind: AudienceStaff, StaffCategory: string(notifications.CategoryStock)},
		EventVariables: []Variable{
			text("window_days", 30), text("min_days_left", 8), text("item_count", 2),
			{Name: "items", Type: VariableList, Fields: []Variable{
				text("product_name", "Pão de queijo 400g"), text("sku", "PQ-400"),
				text("image_url", "https://placehold.co/112x112/png"), text("quantity", 7),
				text("expiry_date", "30/10/2026"), text("days_left", 19), text("price", "€ 4,99"), text("sale_price", "€ 3,99"),
			}},
		}},
	// #341: once as a product's total stock crosses its low line or 0.
	{Subject: TriggerProductStockLow, Audience: Audience{Kind: AudienceStaff, StaffCategory: string(notifications.CategoryStock)},
		EventVariables: stockAlertVariables(7)},
	{Subject: TriggerProductStockOut, Audience: Audience{Kind: AudienceStaff, StaffCategory: string(notifications.CategoryStock)},
		EventVariables: stockAlertVariables(0)},
	{Subject: "pms.product.changed", Audience: Audience{Kind: AudienceCustomer}, EventVariables: []Variable{text("product_id", "…")}},
	{Subject: "pms.product.deleted", Audience: Audience{Kind: AudienceCustomer}, EventVariables: []Variable{text("product_id", "…")}},
	{Subject: "pms.category.changed", Audience: Audience{Kind: AudienceCustomer}, EventVariables: []Variable{text("category_id", "…")}},
	{Subject: "integrations.connection.connected", Audience: Audience{Kind: AudienceCustomer},
		EventVariables: []Variable{text("provider", "woocommerce"), text("connection_id", "…")}},
	{Subject: "inventory.stock.changed", Audience: Audience{Kind: AudienceCustomer}, EventVariables: []Variable{text("sku_id", "…")}},
}

// TriggerFor finds subject's trigger, a document email's included.
func TriggerFor(subject string) (Trigger, bool) {
	if t, ok := ruleTriggerFor(subject); ok {
		return t, true
	}
	for _, t := range DocumentTriggers {
		if t.Subject == subject {
			return t, true
		}
	}
	return Trigger{}, false
}

func ruleTriggerFor(subject string) (Trigger, bool) {
	for _, t := range Triggers {
		if t.Subject == subject {
			return t, true
		}
	}
	return Trigger{}, false
}

// KnownTriggerSubjects lists every trigger's subject.
func KnownTriggerSubjects() []string {
	out := make([]string, len(Triggers))
	for i, t := range Triggers {
		out[i] = t.Subject
	}
	return out
}

// ValidTriggerSubject reports whether a rule may fire on subject: never
// on a document email's, which the documents send themselves.
func ValidTriggerSubject(subject string) bool {
	_, ok := ruleTriggerFor(subject)
	return ok
}

// AudienceFor returns who subject's messages go to by default.
func AudienceFor(subject string) Audience {
	if t, ok := TriggerFor(subject); ok {
		return t.Audience
	}
	return Audience{Kind: AudienceCustomer}
}
