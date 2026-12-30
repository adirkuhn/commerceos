package events

// Order management actions (backend/application/oms). Typed events
// oms.sales_order.status_changed and payments.refund.* stay as they are.
var (
	SalesOrderCreated = defineAction("oms.sales_order.created",
		"A sales order was created. data: source (manual, pos, ...), status, number, currency_code, total_minor_units, customer_id, sales_channel_id, warehouse_id, line_count, language (the language it was placed in; empty when unknown).")
	SalesOrderUpdated = defineAction("oms.sales_order.updated",
		"A sales order's flags, totals or header changed (changes: fulfilled, packed, needs_sku_review, needs_stock_review, total_minor_units; for header_updated also number, order_key, customer_id, billing_* and shipping_* address fields, customer_note, payment_method, payment_method_title, shipping_method, shipping_method_title, transaction_id, payment_provider, payment_external_id, date_paid, date_completed). data.reason says why: picking_completed, packing_completed, marked_picked, line_item_added, line_items_linked, stock_shortfall, stock_restored, stock_review_repair, header_updated (a staff edit, a webshop re-import or a payment). A status change is never listed here: oms.sales_order.status_changed carries it, as oms.sales_order.language_changed carries a language change.")
	SalesOrderLanguageChanged = defineAction("oms.sales_order.language_changed",
		"A sales order's language changed: its customer chose another one for it in the webshop, read on a re-import (changes: language). data: customer_id (empty for a guest order), language. Its customer takes it when staff did not set their language by hand.")
	SalesOrderDeliveryRebooked = defineAction("oms.sales_order.delivery_rebooked",
		"A sales order's own delivery was booked, moved to another day or time range, or cleared, e.g. by a webshop re-import (changes: delivery_date, delivery_slot, delivery_presence_confirmed_at, ship_by_date; null when there is none).")
	SalesOrderEdited = defineAction("oms.sales_order.edited",
		"Staff edited a manual sales order: its lines were replaced and its addresses, note and totals set (changes: number, warehouse_id, customer_id, shipping_total_minor_units, fee_total_minor_units, tax_total_minor_units, total_minor_units). Sold stock is put back and taken again; inventory raises its own events. data: line_count.")
	SalesOrderChargesLined = defineAction("oms.sales_order.charges_lined",
		"An older sales order's shipping and fees, kept only as amounts on it, became its lines (the charge-line backfill) (changes: tax_total_minor_units when shipping charged at 0% took the goods' VAT out of its amount, shipping_total_minor_units, fee_label, fee_total_minor_units when a WooCommerce order was read again). data: line_count, refetched.")
	SalesOrderMissingLinesAdded = defineAction("oms.sales_order.missing_lines_added",
		"Product lines the first WooCommerce import left out were added to an older sales order (the missing-line backfill); its total and stock stay as they were (changes: tax_total_minor_units when shipping charged at 0% now takes the goods' VAT out of its amount). data: line_count, unlinked_line_count.")
	SalesOrderDiscountSpread = defineAction("oms.sales_order.discount_spread",
		"A till discount stored on an older point-of-sale order was taken off its lines (the till-discount repair), as a new sale's is; its total, VAT total and stock stay as they were. Each changed line raises oms.sales_order_line_item.updated with its amounts before and after. data: line_count, discount_total_minor_units, lines_total_before_minor_units, lines_total_after_minor_units.")
	SalesOrderDeleted = defineAction("oms.sales_order.deleted",
		"A sales order was deleted with its lines (sold stock is put back; inventory raises its own events). data: source, number, status, stock_restored.")
	SalesOrderLineItemAdded = defineAction("oms.sales_order_line_item.added",
		"A line was added to a sales order. data: sales_order_id, sku_id, quantity, price_minor_units, total_minor_units.")
	SalesOrderLineItemUpdated = defineAction("oms.sales_order_line_item.updated",
		"A sales order line changed (changes: stock_status -- pending when stock couldn't be taken yet, decremented once it was; total_minor_units and total_tax_minor_units when a till discount was spread over it). data: sales_order_id, reason (stock_shortfall, stock_taken, stock_review_repair, discount_spread).")
	SalesOrderLineItemLinked = defineAction("oms.sales_order_line_item.linked",
		"A sales order line was linked to a catalog SKU (changes: sku_id). data: sales_order_id, source -- manual, or pick_scan (matched by product name when the SKU was scanned).")
	SalesOrderPaymentRemoved = defineAction("oms.sales_order.payment_removed",
		"Staff removed a sales order's payment, the reverse of marking it paid, on the order or by deleting the invoice payment recorded from it (changes: date_paid, status, payment_parts -- the number of parts that paid it). The invoice payments recorded from the order are deleted in the same transaction, each raising invoices.payment.deleted. data: source (order or invoice), invoice_id, invoice_payment_ids.")
	SalesOrderRefundCreated = defineAction("oms.sales_order_refund.created",
		"A refund was recorded for part of a sales order line, refunded in picking or packing: what the customer is owed back for it, VAT included. It is open until paid back: pending when its route (route: the sales channel or payment provider that pays it back) will be asked by the refund_dispatch job, by_hand when the order has none or the shop's setting for it says so (dispatch_state; by_hand_reason says why, also kept as the refund's last_error). data: sales_order_id, line_item_id, quantity, amount_minor_units, currency_code, state, dispatch_state, route, reason, source_change_id, reference, by_hand_reason.")
	SalesOrderRefundPaid = defineAction("oms.sales_order_refund.paid",
		"A sales order's refund was paid back to the customer: staff marked it paid (how: by_hand), its route confirmed it (how: channel) or staff matched it to a refund made in the channel (how: matched) (changes: state, dispatch_state, paid_on, reference, channel_refund_reference, recheck_due_at -- when its route reads it again, see recheck_confirmed / disappeared). data: sales_order_id, line_item_id, amount_minor_units, currency_code, how, route, channel_amount_minor_units.")
	SalesOrderRefundSent = defineAction("oms.sales_order_refund.sent",
		"The refund_dispatch job is asking a refund's route to pay it back, having read the route's refunds first and found none that is or could be it (changes: attempts, last_attempt_at). Recorded before the request goes out, so a crash in between is never taken for no request. data: sales_order_id, route, amount_minor_units, currency_code, remaining_minor_units.")
	SalesOrderRefundFailed = defineAction("oms.sales_order_refund.failed",
		"A refund's route refused it, or it must not be sent (more than is left to refund, the order not paid, another currency): it waits for staff, never sent again by itself (changes: dispatch_state, last_error). data: sales_order_id, route, amount_minor_units, currency_code, reason.")
	SalesOrderRefundCheckNeeded = defineAction("oms.sales_order_refund.check_needed",
		"It is unclear whether a refund's route paid it (no clear answer, the route unreachable, a refund there not linked to any here, another amount, recorded without paying), or a check found the route has nothing that could be it so it may be tried again (check_outcome none_found) (changes: dispatch_state, check_outcome, last_error, last_checked_at). data: sales_order_id, route, candidate_references, channel_refund_reference.")
	SalesOrderRefundDeferred = defineAction("oms.sales_order_refund.deferred",
		"A pending refund is left for later: its route could not be read before sending, holds it as pending, or the last request may still be handled (changes: not_before, last_error, channel_refund_reference). data: sales_order_id, route.")
	SalesOrderRefundHandedToStaff = defineAction("oms.sales_order_refund.handed_to_staff",
		"A pending refund is left to staff to pay back by hand, nothing more sent: right before sending, the shop's setting for its route now says by hand (a WooCommerce payment method set to by hand, or the order older than the method's age limit), or its route recorded it without moving money as the shop asked (WooCommerce, record only: channel_refund_reference set) (changes: dispatch_state, last_error -- why, channel_refund_reference). data: sales_order_id, route, reason, channel_amount_minor_units.")
	SalesOrderRefundRetryRequested = defineAction("oms.sales_order_refund.retry_requested",
		"Staff chose Try again on a failed refund, or one the route confirmed it has no refund for: it is pending again, read again before it is sent (changes: dispatch_state, retries, ignored_channel_refunds -- route refunds staff confirmed are different). data: sales_order_id, route.")
	SalesOrderRefundSendRequested = defineAction("oms.sales_order_refund.send_requested",
		"Staff chose to send a refund waiting by hand (or failed, or one its route has nothing for) to its channel, choosing how -- through the gateway, or recorded in the channel only while staff pay the customer -- over the payment method's setting and age limit for this refund: it is pending again, and the route's refunds are read before it is sent (changes: dispatch_state, check_outcome, send_mode, retries). data: sales_order_id, route, mode.")
	SalesOrderRefundDismissed = defineAction("oms.sales_order_refund.dismissed",
		"Staff dismissed a refund as not needed, with a reason (changes: state, dispatch_state, dispatch_note). It is never sent afterwards. data: sales_order_id, amount_minor_units, currency_code.")
	SalesOrderRefundPaymentReverted = defineAction("oms.sales_order_refund.payment_reverted",
		"Staff undid marking a refund as paid by hand, with a reason: it is open again, to be checked by hand (changes: state, dispatch_state, paid_on, reference, dispatch_note). data: sales_order_id, amount_minor_units, currency_code.")
	SalesOrderRefundRecheckConfirmed = defineAction("oms.sales_order_refund.recheck_confirmed",
		"A refund paid automatically through a route that reads its refunds again later (WooCommerce, the payment method's check again after) was read again when due: the route still has it, it stays paid (changes: rechecked_at, last_error). data: sales_order_id, route, channel_refund_reference.")
	SalesOrderRefundDisappeared = defineAction("oms.sales_order_refund.disappeared",
		"A refund paid automatically was read again when due and its route has it no more, or holds it as failed (the Revolut plugin deletes the WooCommerce refund when Revolut refuses it later): the customer is owed it again, check by hand with check_outcome disappeared, the gone channel refund unlinked; the order is flagged for a manual refund. Its invoice payment, if any, stays (changes: state, dispatch_state, check_outcome, paid_on, reference, channel_refund_reference, rechecked_at, last_error). data: sales_order_id, route, amount_minor_units, currency_code, channel_refund_reference (the gone one), invoice_payment_id.")
	SalesOrderRefundRecheckDeferred = defineAction("oms.sales_order_refund.recheck_deferred",
		"A refund paid automatically was due to be read again but its route could not be read (unreachable, or the connection or its key refused): it stays paid and is read again later (changes: recheck_due_at, last_error). data: sales_order_id, route, reason.")
	SalesOrderRefundLinked = defineAction("oms.sales_order_refund.linked",
		"A sales order's refund was linked to the invoicing document that records it: the order's invoice, made net of it (or, recorded after it was issued, the invoice its payment goes on: after_invoice_issued), the draft credit note made for it, or the negative invoice payment that records it paid back -- one added, or one a bank or payout import recorded already (changes: invoice_id, credit_note_id, after_invoice_issued, invoice_payment_id). data: sales_order_id.")
	SalesOrderRefundUnlinked = defineAction("oms.sales_order_refund.unlinked",
		"The negative invoice payment that recorded a sales order's refund paid back was removed (the refund stays, paid, without a payment; changes: invoice_payment_id), or the draft credit note made for it was deleted or merged away (the refund stays, due for a credit note, made by hand only; changes: credit_note_id). data: sales_order_id, invoice_id.")
	// entity_id is the tenant.
	SalesOrderRefundSettingsUpdated = defineAction("oms.sales_order_refund_settings.updated",
		"The shop switched sending refunds automatically on or off for a refund route (changes: automatic.<route> -- stripe, revolut; WooCommerce is set per payment method, oms.woocommerce_refund_method.updated). Only refunds recorded afterwards follow it: refunds waiting by hand are never sent because a route was switched on.")
	// entity_id is the tenant.
	WooCommerceRefundMethodUpdated = defineAction("oms.woocommerce_refund_method.updated",
		"The shop changed how refunds of WooCommerce orders paid with one payment method are paid back (changes: mode -- gateway, record or by_hand; max_order_age_days -- null for no limit; recheck_after_hours -- 0 for off). Refunds recorded afterwards start by it, and every pending refund is checked against it again right before it is sent. data: payment_method (\"\" for orders without one).")
	SalesOrderActivityRecorded = defineAction("oms.sales_order_activity.recorded",
		"An entry was added to a sales order's activity log. data: sales_order_id, activity_type, summary.")

	PickingSessionStarted = defineAction("oms.picking_session.started",
		"Picking started for a sales order. data: sales_order_id.")
	PickingSessionResumed = defineAction("oms.picking_session.resumed",
		"A paused picking session was picked up again. data: sales_order_id.")
	PickingSessionPaused = defineAction("oms.picking_session.paused",
		"A picking session was paused. data: sales_order_id.")
	PickingSessionReset = defineAction("oms.picking_session.reset",
		"A picking session was started over: its scans were removed. data: sales_order_id, removed_scan_count.")
	PickingSessionAbandoned = defineAction("oms.picking_session.abandoned",
		"An open picking session was closed because packing took over or the order was marked picked. data: sales_order_id, abandoned_by.")
	PickingSessionCompleted = defineAction("oms.picking_session.completed",
		"Picking was finished; staged order changes were applied. data: sales_order_id, completed_by, missing_item_count, change_count.")
	PickScanCreated = defineAction("oms.pick_scan.created",
		"An item was scanned while picking. data: session_id, line_item_id, sku_id, action_type, quantity, reason.")
	PickScanDeleted = defineAction("oms.pick_scan.deleted",
		"A pick scan was undone. data: session_id, line_item_id, sku_id, action_type, quantity.")

	PackingSessionStarted = defineAction("oms.packing_session.started",
		"Packing started for a sales order. data: sales_order_id.")
	PackingSessionReset = defineAction("oms.packing_session.reset",
		"A packing session was started over: its scans were removed. data: sales_order_id, removed_scan_count.")
	PackingSessionCompleted = defineAction("oms.packing_session.completed",
		"Packing was finished; staged order changes (substitutions, extra items, refunds) were applied. data: sales_order_id, completed_by, missing_item_count, change_count, notify_customer (staff left the customer message on).")
	PackScanCreated = defineAction("oms.pack_scan.created",
		"An item was handled while packing. data: session_id, line_item_id, sku_id, action_type (pack, freebie, new_item, substitute, refund), quantity, price_minor_units, original_qty_covered, return_to_stock, reason.")
	PackScanDeleted = defineAction("oms.pack_scan.deleted",
		"A pack scan was undone. data: session_id, line_item_id, sku_id, action_type, quantity.")
)

var SalesOrderLineItemSubstituted = defineAction("oms.sales_order_line_item.substituted",
	"A different product was given for an order line while picking or packing (its stock movements raise inventory events). data: sales_order_id, substitute_sku_id, quantity, original_qty_covered, return_to_stock, source (picking or packing), shipped_without (staff shipped without the substitute: nothing replaced the line).")

// SalesOrderItemsChanged asks the Message Center to tell the customer what
// packing really changed in their order (#297): raised once per packing
// session that refunded or replaced items with the message left on, and
// again by "send again" on the order page.
var SalesOrderItemsChanged = defineAction("oms.sales_order.items_changed",
	"Packing refunded or replaced items and the customer is to be told (the Message Center trigger). data: sales_order_id, packing_session_id, message_key (one message per key: the session, or a new one for send again), resend, change_kind (refund, replacement, both), currency_code, refunded_items (name, quantity, amount_minor_units, reason), replaced_items (original_name, original_quantity, new_name, new_quantity), extra_items (name, quantity, free), refund_total_minor_units, staff_note; message_language when staff chose the language of the message (with remember_language and customer_id when it becomes the customer's language).")

// Order documents (backend/application/documents).
var SalesOrderSent = defineAction("oms.sales_order.sent",
	"An order confirmation went to its customer: emailed with its PDF (now or as planned), or marked as sent by the shop (to whom is not recorded). data: number, method, planned.")

// SalesOrderSendScheduled: an order confirmation's email was planned for later.
var SalesOrderSendScheduled = defineAction("oms.sales_order.send_scheduled",
	"An order confirmation's email was planned for later (to whom is not recorded). data: number.")

// SalesOrderSendCancelled: a planned order confirmation email was cancelled.
var SalesOrderSendCancelled = defineAction("oms.sales_order.send_cancelled",
	"A planned email of an order confirmation was cancelled before it went out. data: number.")

// SalesOrderLayoutChanged: the layout an order's confirmation prints in.
var SalesOrderLayoutChanged = defineAction("oms.sales_order.layout_changed",
	"The layout a sales order's confirmation prints in was changed (changes: layout_id).")

// SalesOrderSenderChanged: the sender identity an order's confirmation
// goes out as.
var SalesOrderSenderChanged = defineAction("oms.sales_order.sender_identity_changed",
	"The sender identity a sales order's confirmation goes out as was changed; null follows its workflow's (changes: sender_identity_id).")
