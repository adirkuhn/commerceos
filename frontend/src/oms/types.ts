// Mirrors backend/api/oms/openapi.yaml
import type { LocalDelivery } from '../deliveries/types'

export interface Address {
  first_name?: string
  last_name?: string
  company?: string
  address_1?: string
  address_2?: string
  city?: string
  state?: string
  postcode?: string
  country?: string
  email?: string
  phone?: string
  // The buyer's VAT number as given for the order (billing only).
  vat_number?: string
}

export type SalesOrderStatus = 'pending' | 'processing' | 'on-hold' | 'shipped' | 'completed' | 'cancelled' | 'refunded' | 'failed' | 'partially_refunded' | 'awaiting_payment'
export type SalesOrderSource = 'pos' | 'manual' | 'woocommerce' | 'bol' | 'whatsapp' | 'internal'

export type SalesOrderSortField = 'occurred_at' | 'customer' | 'source' | 'status' | 'total'
export type SortDirection = 'asc' | 'desc'

// Whether the order's payment succeeded -- derived by the backend from the
// order's status and paid date (see api/oms/openapi.yaml PaymentStatus).
export type PaymentStatus =
  | 'awaiting_payment' | 'awaiting_confirmation' | 'paid' | 'failed'
  | 'refunded' | 'partially_refunded' | 'cancelled_unpaid'

export interface SalesOrder {
  id: string
  tenant_id: string
  source: SalesOrderSource
  external_order_id: string
  number: string
  order_key: string
  status: SalesOrderStatus
  warehouse_id?: string | null
  customer_id?: string | null
  // The quote this order was created from.
  quote_id?: string | null
  billing?: Address
  shipping?: Address
  customer_note?: string
  // The layout its confirmation prints in; null for the shop's default.
  layout_id?: string | null
  // The sender identity its confirmation goes out as; null follows its workflow's.
  sender_identity_id?: string | null
  customer_reference?: string
  currency_code: string
  discount_total_minor_units: number
  shipping_total_minor_units: number
  fee_label?: string
  fee_total_minor_units?: number
  tax_total_minor_units: number
  total_minor_units: number
  payment_method?: string
  payment_method_title?: string
  shipping_method?: string
  shipping_method_title?: string
  transaction_id?: string
  payment_provider?: string
  payment_external_id?: string
  payment_status: PaymentStatus
  // transaction_id when the channel sent one, else payment_external_id.
  payment_reference?: string
  date_paid?: string | null
  date_completed?: string | null
  // ship_by_date: the calendar date (YYYY-MM-DD) the order must be handed
  // to the carrier by -- null/absent when the channel gives no deadline
  // (only bol.com orders carry one).
  ship_by_date?: string | null
  // local_delivery: the day and time range the shop delivers the order
  // itself (no carrier label); absent for a carrier-shipped order.
  local_delivery?: LocalDelivery | null
  occurred_at: string
  created_at: string
  // needs_stock_review: at least one linked (sku_id set) line item's stock
  // decrement is pending -- it hit insufficient stock and is waiting on the
  // "Stock Issues" page's retry action. needs_sku_review: at least one line
  // item was never matched to a catalog SKU -- waiting on the
  // "Unmatched SKUs" page's link action. An order can carry both flags.
  needs_stock_review?: boolean
  needs_sku_review?: boolean
  // A refund in picking or packing could not be paid back through the
  // order's payment provider: staff pay it back by hand (see refunds).
  needs_manual_refund_review?: boolean
  // What the order still owes the customer back (its open refunds, VAT
  // included); 0 or missing when nothing.
  open_refund_minor_units?: number
  // Binary secondary status, independent of status -- true once every item
  // has physically shipped/been picked. false powers the picking scanner
  // app's "orders to pick" search.
  fulfilled?: boolean
  // Fulfilled's packing-phase counterpart -- true once a PackingSession has
  // completed for this order (which also sets fulfilled: picking is
  // optional, an order may be packed without ever being picked).
  packed?: boolean
}

export type StockStatus = 'decremented' | 'pending'

export interface SalesOrderLineItem {
  id: string
  // Null when this line came from an imported order (e.g. WooCommerce)
  // whose SKU string never matched any CommerceOS SKU -- name/sku_code/
  // price/tax below are still populated from whatever the source
  // provided, so the line reads correctly even unlinked.
  sku_id?: string | null
  // A free line: billed only, never stocked, picked or matched to a SKU.
  free_line?: boolean
  // The VAT code the line was taxed under.
  vat_code_id?: string | null
  // The line's category (a revenue account); null the sales account.
  ledger_account_id?: string | null
  name: string
  sku_code: string
  barcode: string
  quantity: number
  // pending: this line's stock decrement is owed (its order's status
  // reduces stock) but hasn't happened -- either sku_id is still null, or
  // the decrement was attempted and hit insufficient stock.
  stock_status?: StockStatus
  price_minor_units: number
  subtotal_minor_units: number
  subtotal_tax_minor_units: number
  total_minor_units: number
  // How much of quantity has been refunded -- the rest is still owed.
  // Optional: older fixtures omit it; missing means 0.
  refunded_quantity?: number
  refunded_amount_minor_units?: number
  total_tax_minor_units: number
  // Whether total_minor_units already holds total_tax_minor_units (shop
  // prices) or has it on top (Woo). Read the totals below instead.
  total_includes_tax?: boolean
  total_excl_tax_minor_units?: number
  total_incl_tax_minor_units?: number
  // What WooCommerce reported as the expiry date sold, snapshotted at
  // import time from the commerceos-woo plugin's order-item meta -- null
  // for every non-Woo line, or a Woo line whose product had no expiry meta
  // set at checkout. This is Woo's own belief, not necessarily the batch
  // CommerceOS's own FEFO allocation actually decremented.
  sold_expiry_date?: string | null
}

// One part of what paid an order -- an order paid in several parts (a
// split payment) has one per part, in the order they were taken.
export interface SalesOrderPayment {
  method: string
  amount_minor_units: number
  // Empty when the payment has none (e.g. cash).
  transaction_id: string
}

// Whether the customer was paid back for a refund.
export type SalesOrderRefundState = 'open' | 'paid' | 'dismissed'

// Where paying a refund back stands (#295 part 2): sent automatically
// through its route (the payment provider CommerceOS took the payment
// with), or paid by hand.
export type SalesOrderRefundDispatchState =
  | 'pending' | 'paid_automatically' | 'by_hand' | 'failed' | 'check_by_hand' | 'paid_by_hand' | 'not_needed'
  // The items added with a price while packing paid it (#335): nothing sent.
  | 'settled'

// For check_by_hand: what the last read of the route found. disappeared:
// paid automatically, but read again later the route had it no more (the
// payment provider may have refused it).
export type SalesOrderRefundCheckOutcome =
  | '' | 'unclear' | 'unreachable' | 'candidate' | 'too_soon' | 'amount_differs' | 'not_paid' | 'none_found' | 'never_sent'
  | 'disappeared'

// One refunded part of an order line (#295): what the customer is owed
// back for it, VAT included, and whether it was paid back.
export interface SalesOrderRefund {
  id: string
  sales_order_id: string
  // Null once the line was removed from the order; item_name stays.
  line_item_id?: string | null
  item_name: string
  quantity: number
  // What is paid back, VAT included: goods_minor_units less the items
  // added with a price while packing (#335).
  amount_minor_units: number
  // The refunded items' value, what the invoice credits. Optional: older
  // fixtures omit it (then the same as amount_minor_units).
  goods_minor_units?: number
  currency_code: string
  state: SalesOrderRefundState
  reason: string
  // YYYY-MM-DD; missing while open.
  paid_on?: string | null
  // The provider's or bank's reference of the payback; '' when not known.
  reference: string
  invoice_id?: string | null
  credit_note_id?: string | null
  invoice_payment_id?: string | null
  // Recorded after the order's invoice was issued: a credit note credits
  // it, not the invoice (#295).
  after_invoice_issued?: boolean
  // Recorded after the invoice was issued and no credit note credits it
  // (any more): "Make credit note" makes one.
  credit_note_due?: boolean
  created_at: string
  // Paying it back (#295 part 2). Optional: older fixtures omit them.
  dispatch_state?: SalesOrderRefundDispatchState
  // The route that pays it back (stripe, revolut, woocommerce); '' when by hand.
  route?: string
  attempts?: number
  last_attempt_at?: string | null
  // The route's last answer when it refused or was unclear.
  last_error?: string
  check_outcome?: SalesOrderRefundCheckOutcome
  channel_refund_reference?: string
  channel_amount_minor_units?: number | null
  dispatch_note?: string
  can_try_again?: boolean
  // A worker is sending it right now: not to be marked paid meanwhile.
  being_sent?: boolean
  // How staff chose to send it to its channel (null: the payment method's
  // setting decides), and the modes they may send it with now.
  send_mode?: SalesOrderRefundSendMode | null
  send_modes?: SalesOrderRefundSendMode[]
  // A refund paid automatically is read again in its route at
  // recheck_due_at (null: it is not); rechecked_at once it was (#295 part 3).
  recheck_due_at?: string | null
  rechecked_at?: string | null
}

// How staff send a refund waiting by hand to WooCommerce: through the
// payment gateway, or only recorded there while they pay the customer.
export type SalesOrderRefundSendMode = 'gateway' | 'record'

// A refund in the route that could be one of ours (#295 part 2): "Check
// again" lists them, to Match one or confirm it is a different refund.
export interface SalesOrderRefundCandidate {
  reference: string
  amount_minor_units: number
  currency_code: string
  status: 'paid' | 'pending' | 'failed' | 'recorded_only'
}

export interface SalesOrderRefundCheck {
  refund: SalesOrderRefund
  candidates: SalesOrderRefundCandidate[]
}

// The dispatch states an open refund can be in: the Refunds to pay filter.
export type RefundToPayState = 'pending' | 'by_hand' | 'failed' | 'check_by_hand'

// One refund still to pay, with its order's facts (Refunds to pay).
export interface RefundToPay {
  refund: SalesOrderRefund
  order_number: string
  ordered_at: string
  customer_id: string | null
  customer_name: string
  payment_method: string
  sales_channel_id: string | null
  sales_channel_name: string
  origin: string
  // The order in the shop's own admin (WooCommerce); '' for any other.
  shop_order_url: string
}

export interface RefundToPayList {
  refunds: RefundToPay[]
  total: number
  by_state: Record<RefundToPayState, number>
}

// Per refund route: whether new refunds on it are sent by themselves.
// WooCommerce is set per payment method instead (WooRefundMethod).
export interface RefundRouteSetting {
  route: 'stripe' | 'revolut'
  automatic: boolean
  default_automatic: boolean
}

// How a refund of a WooCommerce order paid with a method is paid back:
// through the gateway, recorded in WooCommerce only (staff pay the
// customer), or by hand (the default for every method).
export type WooRefundMode = 'gateway' | 'record' | 'by_hand'

export const WOO_REFUND_MODES: readonly WooRefundMode[] = ['gateway', 'record', 'by_hand']

// One WooCommerce payment method's refund setting. payment_method is
// Woo's gateway id ('' for orders without one); title what the last
// order called it; max_order_age_days null for no limit;
// recheck_after_hours 0 for off; saved false while the shop never set it.
export interface WooRefundMethod {
  payment_method: string
  title: string
  orders: number
  mode: WooRefundMode
  max_order_age_days: number | null
  recheck_after_hours: number
  saved: boolean
}

// A method as staff set it, whole.
export interface WooRefundMethodInput {
  payment_method: string
  mode: WooRefundMode
  max_order_age_days: number | null
  recheck_after_hours: number
}

// Staff's "this refund was paid back".
export interface MarkRefundPaidInput {
  paid_on: string
  reference?: string
}

export interface SalesOrderDetail {
  // The order's refunds, oldest first. Optional: older fixtures omit it.
  refunds?: SalesOrderRefund[]
  sales_order: SalesOrder
  line_items: SalesOrderLineItem[]
  // Empty when the source sent no breakdown. Optional: older fixtures (and
  // a backend from before split payments) omit it; missing means none.
  payments?: SalesOrderPayment[]
  // Shipping and fees as lines, each with its own VAT code (line_items
  // are the goods). Optional: older fixtures omit it.
  charge_lines?: SalesOrderChargeLine[]
  // The open packing of an order the carrier scanned while it was still
  // being packed, with changes waiting (#337); null otherwise. Optional:
  // older fixtures omit it.
  unfinished_packing_id?: string | null
}

export type SalesOrderChargeKind = 'shipping' | 'fee'

export interface SalesOrderChargeLine {
  id: string
  kind: SalesOrderChargeKind
  name: string
  total_minor_units: number
  total_tax_minor_units: number
  total_includes_tax: boolean
  total_excl_tax_minor_units: number
  total_incl_tax_minor_units: number
  vat_code_id?: string | null
  ledger_account_id?: string | null
}

// A shipping or fee line sent with an order; without a VAT code it
// follows the VAT of the goods.
export interface CreateSalesOrderChargeLineInput {
  kind: SalesOrderChargeKind
  name?: string
  total_minor_units: number
  total_includes_tax?: boolean
  vat_code_id?: string | null
  ledger_account_id?: string | null
}

export interface CreateSalesOrderLineItemInput {
  // Required unless free_line.
  sku_id?: string
  free_line?: boolean
  vat_code_id?: string | null
  // The line's category (a revenue account); left out: the sales account.
  ledger_account_id?: string | null
  name?: string
  sku_code?: string
  quantity: number
  price_minor_units: number
  subtotal_minor_units?: number
  subtotal_tax_minor_units?: number
  total_minor_units?: number
  total_tax_minor_units?: number
  // True when total_minor_units already holds the VAT (the shop's prices
  // include it); false when the VAT comes on top.
  total_includes_tax?: boolean
}

export interface CreateSalesOrderInput {
  // Confirms this draft order (/sales-order-drafts): it is removed with
  // the order's creation.
  draft_id?: string
  layout_id?: string | null
  number?: string
  order_key?: string
  status?: SalesOrderStatus
  warehouse_id: string
  customer_id?: string | null
  billing?: Address
  shipping?: Address
  customer_note?: string
  customer_reference?: string
  currency_code: string
  discount_total_minor_units?: number
  shipping_total_minor_units?: number
  fee_label?: string
  fee_total_minor_units?: number
  tax_total_minor_units?: number
  total_minor_units?: number
  payment_method?: string
  payment_method_title?: string
  shipping_method?: string
  shipping_method_title?: string
  transaction_id?: string
  date_paid?: string | null
  date_completed?: string | null
  occurred_at: string
  line_items: CreateSalesOrderLineItemInput[]
}

// The order form sent again for an existing manual order (PUT
// /sales-orders/{id}): lines are replaced. An empty number keeps the
// order's own.
// A PUT replaces the whole header, so every field is sent; null clears one.
export type EditSalesOrderInput = Pick<CreateSalesOrderInput,
  'warehouse_id' | 'billing' | 'shipping' | 'customer_note' | 'shipping_total_minor_units'
  | 'tax_total_minor_units' | 'total_minor_units' | 'occurred_at' | 'line_items'> & {
  number: string | null
  customer_id: string | null
  customer_reference: string | null
  fee_label: string | null
  fee_total_minor_units: number | null
  // null: shipping and the fee come from the fields above.
  charge_lines: CreateSalesOrderChargeLineInput[] | null
}

// Header-only edit -- line items are immutable once a sales order is
// created, see backend's UpdateSalesOrderUseCase doc.
export interface UpdateSalesOrderInput {
  number?: string
  order_key?: string
  status?: SalesOrderStatus
  customer_id?: string
  billing?: Address
  shipping?: Address
  customer_note?: string
  customer_reference?: string
  payment_method?: string
  payment_method_title?: string
  shipping_method?: string
  shipping_method_title?: string
  transaction_id?: string
  date_paid?: string
  date_completed?: string
  // Manual override -- set explicitly to flip fulfillment status by hand.
  // Normally set by completePicking instead.
  fulfilled?: boolean
}

export interface LinkLineItemSKUInput {
  sku_id: string
}

export interface RetryStockDecrementResult {
  sales_order: SalesOrder
  // resolved: line items whose decrement succeeded this attempt.
  resolved: number
  // still_pending: line items still insufficient after retrying.
  still_pending: number
}

export interface ForceAcceptStockResult {
  sales_order: SalesOrder
  // resolved: SKU-linked pending line items reconciled and decremented.
  resolved: number
}

// Whether an order's payment can be removed now (backend
// SalesOrderPaymentRemovalUseCase.Check): code is the refusal's error code
// when not; the invoice payments recorded from the order go with it.
export interface PaymentRemoval {
  allowed: boolean
  code: string
  message: string
  invoice_id: string | null
  invoice_number: string | null
  invoice_payment_ids: string[]
}

// SalesOrderActivity is one entry in an order's structured activity log --
// separate from the single freeform customer_note field, used for
// system-recorded events (MyParcel order export, shipment creation, label
// print, and their failures), each tied to the acting user.
export interface SalesOrderActivity {
  id: string
  sales_order_id: string
  user_id: string
  activity_type: string
  summary: string
  metadata: Record<string, unknown>
  created_at: string
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}

// PickList mirrors api/oms's PickList -- a read-only "what to fetch off the
// shelves" view across several orders, summed per SKU. sku_id null means
// the order line was never linked to a catalog SKU (grouped by name).
export interface PickListOrderLine {
  sales_order_id: string
  order_number: string
  line_item_id: string
  quantity: number
}

export interface PickListItem {
  sku_id: string | null
  sku_code: string
  barcode: string
  name: string
  total_quantity: number
  orders: PickListOrderLine[]
}

export interface PickList {
  items: PickListItem[]
}

// OrderQueue mirrors api/oms's OrderQueue -- every order still to be
// packed, each with whoever is actively working it (lock null when free).
export type QueueLockActivity = 'picking' | 'packing'

export interface QueueLock {
  activity: QueueLockActivity
  user_id: string
  since: string
}

export interface QueueEntry {
  sales_order: SalesOrder
  lock: QueueLock | null
  // Packing has this order (someone is packing it, or packing already
  // recorded something) -- picking shows it as a read-only item list.
  in_packing: boolean
}

export interface OrderQueue {
  entries: QueueEntry[]
  // Every order the page is from (on the frozen view: the day listed).
  total: number
  // Regular / frozen tab counts, on those views.
  counts?: QueueTabCounts
  // The frozen view's delivery days, earliest first; date null: not
  // booked yet.
  days?: QueueDayCount[]
  // The day the frozen view lists: a date, 'none' or 'all'.
  date?: string
}

export interface QueueTabCounts {
  regular: number
  frozen: number
}

export interface QueueDayCount {
  date: string | null
  count: number
}

// The label an order currently has (shipping's newest shipment not
// cancelled); carrier is a CARRIERS id.
export interface PackedLabel {
  shipment_id: string
  carrier: number
  barcode: string
  tracking_url: string
}

// An order whose packing was finished (the packing page's Packed tab).
export interface PackedOrder {
  sales_order: SalesOrder
  packed_at: string
  // lm2 user id.
  packed_by: string
  // The finished packing session -- what was scanned.
  packing_session_id: string
  // null: no carrier label (yet, or an own delivery).
  label: PackedLabel | null
}

export interface PackedOrders {
  // "YYYY-MM-DD": the days listed, both included.
  from: string
  to: string
  entries: PackedOrder[]
  total: number
}

// One order change picking or packing applied -- GET
// /sales-orders/{id}/line-changes.
export type LineChangeAction = 'substitute' | 'freebie' | 'new_item' | 'refund'

export interface SalesOrderLineChange {
  id: string
  step: 'picking' | 'packing'
  action: LineChangeAction
  // The line replaced or refunded, or the line an extra item became; null
  // for an extra shipped without (no stock).
  line_item_id?: string | null
  // The product packed: the substitute, the extra item or the refunded
  // line's own SKU. Empty strings when the SKU was deleted.
  sku_id: string
  sku_code: string
  product_name: string
  variant_name: string
  quantity: number
  original_qty_covered?: number | null
  return_to_stock: boolean
  price_minor_units?: number | null
  // What the change moved, VAT included: a refund's money back or what an
  // added extra charged. Null for a substitute or an extra never added.
  amount_minor_units?: number | null
  // Staff's note; for an extra item, the name it was added as.
  reason: string
  // A substitute staff shipped without (no stock): the line was not replaced.
  shipped_without?: boolean
  by: string
  at: string
}

// A shipping method the shop's orders came in with: the channel's method
// id, the title of its latest order, how many orders used it and when.
export interface UsedShippingMethod {
  method: string
  title: string
  orders: number
  last_used_at: string
}
