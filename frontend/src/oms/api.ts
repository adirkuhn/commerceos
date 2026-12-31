import type { QueueView } from './queueView/queueView'
import type { SalesOrder, SalesOrderDetail, SalesOrderRefund, SalesOrderRefundCheck, SalesOrderRefundSendMode, RefundToPayList, RefundToPayState, RefundRouteSetting, WooRefundMethod, WooRefundMethodInput, MarkRefundPaidInput, SalesOrderStatus, SalesOrderSource, CreateSalesOrderInput, EditSalesOrderInput, UpdateSalesOrderInput, APIResponse, SalesOrderSortField, SortDirection, LinkLineItemSKUInput, RetryStockDecrementResult, ForceAcceptStockResult, SalesOrderActivity, SalesOrderLineChange, PaymentRemoval, PickList, OrderQueue, PackedOrders, UsedShippingMethod } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import { fetchPdf, fileNameOf } from '../documents/pdf'
import { saved } from '../entities/entityCache'
import { newSendKey, sentOrThrow } from '../documents/sendOnce'
import type { DocumentEmailStart, DocumentSendRequest } from '../documents/DocumentSendForm'
import type { DocumentSend } from '../documents/DocumentSends'

export type OrderSend = DocumentSend

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/sales-orders`
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(path, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  if (res.status === 204) return null as T
  const body: APIResponse<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as T
}

export interface ListSalesOrdersParams {
  page?: number
  perPage?: number
  sortBy?: SalesOrderSortField
  sortDir?: SortDirection
  // needsStockReview/needsSkuReview: pass true to narrow to flagged orders
  // -- the "Stock Issues"/"Unmatched SKUs" pages. Omit for the normal
  // unfiltered sales orders list.
  needsStockReview?: boolean
  needsSkuReview?: boolean
  // fulfilled: false powers the picking scanner app's "orders to pick"
  // search. Omit for the normal unfiltered sales orders list.
  fulfilled?: boolean
  // awaitingPicking: true is the picking queue -- not yet picked, still
  // pending/processing/on-hold, not a POS sale. The rule lives in the
  // backend (ListSalesOrdersFilter.AwaitingPicking).
  awaitingPicking?: boolean
  // packed: filter on the order's packing status. Omit for the normal
  // unfiltered sales orders list.
  packed?: boolean
  // status: narrows to the given statuses -- combined with fulfilled:false,
  // the picking screens use this to exclude completed/cancelled/refunded/
  // failed orders. Omit for the normal unfiltered sales orders list.
  status?: SalesOrderStatus[]
  // source: narrows to the given channels (Sales Orders page's own filter).
  // Omit (or empty) for every channel.
  source?: SalesOrderSource[]
  // customerId: narrows to one customer's orders -- the Customer detail
  // page's order history and lifetime-spend figures. Omit for the normal
  // unfiltered sales orders list.
  customerId?: string
  // shipDue: true narrows to orders due to ship today or already late
  // (ship_by_date on/before today, not shipped yet) -- the Today page's
  // "orders to ship today" button. The rule lives in the backend
  // (ListSalesOrdersFilter.ShipDueOnOrBefore).
  shipDue?: boolean
  // deliveryFrom/deliveryTo: "YYYY-MM-DD" -- orders with a booked own
  // delivery on a day in the range, both ends inclusive.
  deliveryFrom?: string
  deliveryTo?: string
  // Orders created from this quote.
  quoteId?: string
  // 'open': orders with a refund still to be paid back.
  refund?: 'open'
}

export interface ListSalesOrdersResult {
  salesOrders: SalesOrder[]
  total: number
}

export async function listSalesOrders(token: string, params: ListSalesOrdersParams = {}): Promise<ListSalesOrdersResult> {
  const qs = new URLSearchParams()
  if (params.page) qs.set('page', String(params.page))
  if (params.perPage) qs.set('per_page', String(params.perPage))
  if (params.sortBy) qs.set('sort_by', params.sortBy)
  if (params.sortDir) qs.set('sort_dir', params.sortDir)
  if (params.needsStockReview !== undefined) qs.set('needs_stock_review', String(params.needsStockReview))
  if (params.needsSkuReview !== undefined) qs.set('needs_sku_review', String(params.needsSkuReview))
  if (params.fulfilled !== undefined) qs.set('fulfilled', String(params.fulfilled))
  if (params.packed !== undefined) qs.set('packed', String(params.packed))
  if (params.awaitingPicking) qs.set('awaiting_picking', 'true')
  for (const status of params.status ?? []) qs.append('status', status)
  for (const source of params.source ?? []) qs.append('source', source)
  if (params.customerId) qs.set('customer_id', params.customerId)
  if (params.quoteId) qs.set('quote_id', params.quoteId)
  if (params.shipDue) qs.set('ship_due', 'true')
  if (params.deliveryFrom) qs.set('delivery_from', params.deliveryFrom)
  if (params.deliveryTo) qs.set('delivery_to', params.deliveryTo)
  if (params.refund) qs.set('refund', params.refund)
  const query = qs.toString()

  const result = await request<{ sales_orders: SalesOrder[]; total: number }>(
    `${base()}${query ? `?${query}` : ''}`, token,
  )
  return { salesOrders: result.sales_orders, total: result.total }
}

// The packing screens' queue: every unpacked order with who is working it.
// Lives outside /sales-orders on the backend, hence the separate base.
// A queue page: view, and on the frozen view a delivery day (a date,
// 'none', 'next' or 'all' -- see QueueDay).
export interface QueueParams {
  page?: number
  perPage?: number
  view?: QueueView
  day?: string | null
}

function queueQuery(params: QueueParams): URLSearchParams {
  const qs = new URLSearchParams()
  if (params.page) qs.set('page', String(params.page))
  if (params.perPage) qs.set('per_page', String(params.perPage))
  if (params.view && params.view !== 'all') qs.set('view', params.view)
  if (params.view === 'frozen' && params.day) qs.set('date', params.day)
  return qs
}

export function listPackingQueue(token: string, params: QueueParams = {}): Promise<OrderQueue> {
  const qs = queueQuery(params)
  const query = qs.toString()
  return request<OrderQueue>(`${appEnv().VITE_API_BASE_URL}/packing-queue${query ? `?${query}` : ''}`, token)
}

// The packing page's Packed tab: orders packed on day ("YYYY-MM-DD"; the
// shop's today when left out), most recently packed first.
// The Packed tab's filter: days from..to (both included; from null is
// today, to null is from), regular or frozen only, and a search.
export interface PackedOrdersFilter {
  from?: string | null
  to?: string | null
  kind?: PackedKind | null
  q?: string | null
}

export type PackedKind = 'regular' | 'frozen'

export function listPackedOrders(token: string, params: PackedOrdersFilter & { perPage?: number } = {}): Promise<PackedOrders> {
  const qs = new URLSearchParams()
  if (params.from) qs.set('from', params.from)
  if (params.to) qs.set('to', params.to)
  if (params.kind) qs.set('view', params.kind)
  if (params.q?.trim()) qs.set('q', params.q.trim())
  if (params.perPage) qs.set('per_page', String(params.perPage))
  const query = qs.toString()
  return request<PackedOrders>(`${appEnv().VITE_API_BASE_URL}/packed-orders${query ? `?${query}` : ''}`, token)
}

// Sends the customer the message about what the order's last packing
// refunded or replaced again (#297); it goes out shortly after.
export function resendPackingMessage(token: string, id: string): Promise<{ queued: boolean }> {
  return request<{ queued: boolean }>(`${base()}/${id}/resend-packing-message`, token, { method: 'POST' })
}

// Picking list mode: marks the whole order picked in one action.
export function markOrderPicked(token: string, id: string): Promise<null> {
  return request<null>(`${base()}/${id}/mark-picked`, token, { method: 'POST' })
}

// The picking screens' queue: every order still to be picked, with who is
// working it and whether packing has it (in_packing).
export function listPickingQueue(token: string, params: QueueParams = {}): Promise<OrderQueue> {
  const qs = queueQuery(params)
  const query = qs.toString()
  return request<OrderQueue>(`${appEnv().VITE_API_BASE_URL}/picking-queue${query ? `?${query}` : ''}`, token)
}

export function getPickList(token: string, salesOrderIds: string[]): Promise<PickList> {
  const qs = new URLSearchParams()
  for (const id of salesOrderIds) qs.append('sales_order_id', id)
  return request<PickList>(`${base()}/pick-list?${qs.toString()}`, token)
}

// The shipping methods the shop's orders came in with, most used first.
export function listUsedShippingMethods(token: string): Promise<UsedShippingMethod[]> {
  return request<UsedShippingMethod[]>(`${base()}/shipping-methods`, token)
}

export function getSalesOrder(token: string, id: string): Promise<SalesOrderDetail> {
  return request<SalesOrderDetail>(`${base()}/${id}`, token)
}

export function listSalesOrderActivities(token: string, id: string): Promise<{ activities: SalesOrderActivity[] }> {
  return request<{ activities: SalesOrderActivity[] }>(`${base()}/${id}/activities`, token)
}

export async function listSalesOrderLineChanges(token: string, id: string): Promise<SalesOrderLineChange[]> {
  const res = await request<{ changes: SalesOrderLineChange[] }>(`${base()}/${id}/line-changes`, token)
  return res.changes
}

export function createSalesOrder(token: string, input: CreateSalesOrderInput): Promise<SalesOrderDetail> {
  return request<SalesOrderDetail>(base(), token, { method: 'POST', body: JSON.stringify(input) })
}

export function editSalesOrder(token: string, id: string, input: EditSalesOrderInput): Promise<SalesOrderDetail> {
  return saved('order', id)(request<SalesOrderDetail>(`${base()}/${id}`, token, { method: 'PUT', body: JSON.stringify(input) }))
}

export function updateSalesOrder(token: string, id: string, input: UpdateSalesOrderInput): Promise<SalesOrder> {
  return saved('order', id)(request<SalesOrder>(`${base()}/${id}`, token, { method: 'PATCH', body: JSON.stringify(input) }))
}

// Marks an order that waits for its payment as paid: it gets a paid date
// and moves to processing (a pending one takes its stock then).
export function markSalesOrderPaid(token: string, id: string): Promise<SalesOrder> {
  return saved('order', id)(request<SalesOrder>(`${base()}/${id}/mark-paid`, token, { method: 'POST' }))
}

// The order's refunds, oldest first.
export async function listSalesOrderRefunds(token: string, orderId: string): Promise<SalesOrderRefund[]> {
  const result = await request<{ refunds: SalesOrderRefund[] }>(`${base()}/${encodeURIComponent(orderId)}/refunds`, token)
  return result.refunds
}

// One refund by its id (its hover card and short link).
export function getSalesOrderRefund(token: string, refundId: string): Promise<SalesOrderRefund> {
  return request<SalesOrderRefund>(`${appEnv().VITE_API_BASE_URL}/sales-order-refunds/${encodeURIComponent(refundId)}`, token)
}

// Records a refund paid back to the customer; paid already, it comes back
// unchanged.
export async function markSalesOrderRefundPaid(token: string, orderId: string, refundId: string, input: MarkRefundPaidInput): Promise<SalesOrderRefund> {
  const refund = await saved('refund', refundId)(request<SalesOrderRefund>(
    `${base()}/${encodeURIComponent(orderId)}/refunds/${encodeURIComponent(refundId)}/mark-paid`, token,
    { method: 'POST', body: JSON.stringify(input) },
  ))
  return saved('order', orderId)(Promise.resolve(refund))
}

function refundPath(orderId: string, refundId: string, action: string): string {
  return `${base()}/${encodeURIComponent(orderId)}/refunds/${encodeURIComponent(refundId)}/${action}`
}

// The refund and its order change: both cached records are refreshed.
async function refundAction<T>(orderId: string, refundId: string, call: Promise<T>): Promise<T> {
  const out = await saved('refund', refundId)(call)
  return saved('order', orderId)(Promise.resolve(out))
}

// "Check again": reads the refund's route, sending nothing; returns the
// route's refunds that could be it.
export function checkSalesOrderRefund(token: string, orderId: string, refundId: string): Promise<SalesOrderRefundCheck> {
  return refundAction(orderId, refundId, request<SalesOrderRefundCheck>(refundPath(orderId, refundId, 'check'), token, { method: 'POST' }))
}

// "Try again": the refund is pending again; confirmDifferent are route
// refunds staff confirmed are not this one.
export function tryAgainSalesOrderRefund(token: string, orderId: string, refundId: string, confirmDifferent: string[] = []): Promise<SalesOrderRefund> {
  const body = confirmDifferent.length > 0 ? JSON.stringify({ confirm_different: confirmDifferent }) : undefined
  return refundAction(orderId, refundId, request<SalesOrderRefund>(refundPath(orderId, refundId, 'try-again'), token, { method: 'POST', body }))
}

// "Send through gateway" / "Record in WooCommerce": the refund is pending
// again with the mode staff chose; the refund_dispatch job sends it after
// reading the channel's refunds.
export function sendSalesOrderRefund(token: string, orderId: string, refundId: string, mode: SalesOrderRefundSendMode): Promise<SalesOrderRefund> {
  return refundAction(orderId, refundId, request<SalesOrderRefund>(refundPath(orderId, refundId, 'send'), token,
    { method: 'POST', body: JSON.stringify({ mode }) }))
}

// "Match": links the refund to a refund that exists in its route; pays nothing.
export function matchSalesOrderRefund(token: string, orderId: string, refundId: string, reference: string, acceptAmountDifference = false): Promise<SalesOrderRefund> {
  return refundAction(orderId, refundId, request<SalesOrderRefund>(refundPath(orderId, refundId, 'match'), token,
    { method: 'POST', body: JSON.stringify({ reference, accept_amount_difference: acceptAmountDifference }) }))
}

// "Undo": a refund marked paid by mistake is open again, to check by hand.
export function undoSalesOrderRefundPaid(token: string, orderId: string, refundId: string, note: string): Promise<SalesOrderRefund> {
  return refundAction(orderId, refundId, request<SalesOrderRefund>(refundPath(orderId, refundId, 'undo-paid'), token,
    { method: 'POST', body: JSON.stringify({ note }) }))
}

// "Refund not needed": dismisses the refund, with a reason.
export function dismissSalesOrderRefund(token: string, orderId: string, refundId: string, note: string): Promise<SalesOrderRefund> {
  return refundAction(orderId, refundId, request<SalesOrderRefund>(refundPath(orderId, refundId, 'dismiss'), token,
    { method: 'POST', body: JSON.stringify({ note }) }))
}

export interface ListRefundsToPayParams {
  states?: RefundToPayState[]
  // A route key, or 'none' for refunds whose order has no route.
  route?: string
  salesChannelId?: string
  page?: number
  perPage?: number
}

// Every refund still owed to a customer, newest first (Refunds to pay).
export function listRefundsToPay(token: string, params: ListRefundsToPayParams = {}): Promise<RefundToPayList> {
  const q = new URLSearchParams()
  for (const s of params.states ?? []) q.append('state', s)
  if (params.route) q.set('route', params.route)
  if (params.salesChannelId) q.set('sales_channel_id', params.salesChannelId)
  if (params.page) q.set('page', String(params.page))
  if (params.perPage) q.set('per_page', String(params.perPage))
  const qs = q.toString()
  return request<RefundToPayList>(`${appEnv().VITE_API_BASE_URL}/sales-order-refunds${qs ? `?${qs}` : ''}`, token)
}

function refundSettingsPath(): string {
  return `${appEnv().VITE_API_BASE_URL}/sales-order-refund-settings`
}

// Per refund route, whether new refunds on it are sent automatically.
export async function getRefundSettings(token: string): Promise<RefundRouteSetting[]> {
  return (await request<{ routes: RefundRouteSetting[] }>(refundSettingsPath(), token)).routes
}

// Switches the routes given; the others keep theirs.
export async function updateRefundSettings(token: string, routes: { route: string; automatic: boolean }[]): Promise<RefundRouteSetting[]> {
  return (await request<{ routes: RefundRouteSetting[] }>(refundSettingsPath(), token, { method: 'PUT', body: JSON.stringify({ routes }) })).routes
}

function wooRefundMethodsPath(): string {
  return `${appEnv().VITE_API_BASE_URL}/woocommerce-refund-methods`
}

// Every WooCommerce payment method with how its refunds are paid back.
export async function listWooRefundMethods(token: string): Promise<WooRefundMethod[]> {
  return request<WooRefundMethod[]>(wooRefundMethodsPath(), token)
}

// Sets the methods given, each whole; the others keep theirs.
export async function updateWooRefundMethods(token: string, methods: WooRefundMethodInput[]): Promise<WooRefundMethod[]> {
  return request<WooRefundMethod[]>(wooRefundMethodsPath(), token, { method: 'PUT', body: JSON.stringify({ methods }) })
}

// Removes the order's payment, the reverse of markSalesOrderPaid; the
// invoice payments recorded from it go too.
export function removeSalesOrderPayment(token: string, id: string): Promise<SalesOrder> {
  return saved('order', id)(request<SalesOrder>(`${base()}/${id}/payment`, token, { method: 'DELETE' }))
}

export function getSalesOrderPaymentRemoval(token: string, id: string): Promise<PaymentRemoval> {
  return request<PaymentRemoval>(`${base()}/${id}/payment-removal`, token)
}

export function deleteSalesOrder(token: string, id: string): Promise<null> {
  return request<null>(`${base()}/${id}`, token, { method: 'DELETE' })
}

export interface BulkUpdateSalesOrdersInput {
  orderIds: string[]
  status?: SalesOrderStatus
  fulfilled?: boolean
}

export interface BulkUpdateSalesOrdersResult {
  updated: string[]
  failed: { orderId: string; error: string }[]
}

// bulkUpdateSalesOrders: every order_id is attempted independently -- one
// failing doesn't stop the rest, see the result's updated/failed split.
export async function bulkUpdateSalesOrders(token: string, input: BulkUpdateSalesOrdersInput): Promise<BulkUpdateSalesOrdersResult> {
  const result = await request<{ updated?: string[]; failed?: { order_id?: string; error?: string }[] }>(
    `${base()}/bulk-status`, token,
    { method: 'POST', body: JSON.stringify({ order_ids: input.orderIds, status: input.status, fulfilled: input.fulfilled }) },
  )
  return {
    updated: result.updated ?? [],
    failed: (result.failed ?? []).map(f => ({ orderId: f.order_id ?? '', error: f.error ?? '' })),
  }
}

// retryStockDecrement re-attempts the stock decrement for every line item
// on this order whose decrement is pending (sku_id linked, but an earlier
// attempt hit insufficient stock) -- the "Stock Issues" page's resolve
// action, run after staff fix the underlying stock. A line item still
// insufficient after retrying is not an error -- see still_pending.
export function retryStockDecrement(token: string, id: string): Promise<RetryStockDecrementResult> {
  return request<RetryStockDecrementResult>(`${base()}/${id}/retry-stock`, token, { method: 'POST' })
}

// forceAcceptStock bypasses the insufficiency check for every SKU-linked
// pending line item on this order -- the "Stock Issues" page's override
// action, for when staff know the item physically exists and the tracked
// ledger is just wrong. Unlike retryStockDecrement, always resolves every
// eligible line item.
export function forceAcceptStock(token: string, id: string): Promise<ForceAcceptStockResult> {
  return request<ForceAcceptStockResult>(`${base()}/${id}/force-accept-stock`, token, { method: 'POST' })
}

// linkLineItemSku links a line item that was imported without a matching
// catalog SKU to a real one -- the "Unmatched SKUs" page's resolve action.
// Does not itself retry the stock decrement; call retryStockDecrement
// separately afterward.
export function linkLineItemSku(token: string, salesOrderId: string, lineItemId: string, input: LinkLineItemSKUInput): Promise<SalesOrder> {
  return request<SalesOrder>(`${base()}/${salesOrderId}/line-items/${lineItemId}/link-sku`, token, {
    method: 'POST', body: JSON.stringify(input),
  })
}

/** The order confirmation as a PDF, in the customer's language. */
export function salesOrderPdf(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${base()}/${encodeURIComponent(id)}/pdf`)
}

/** Sends the order confirmation: emails it now or later, or marks it as sent. */
export async function sendSalesOrder(token: string, id: string, input: DocumentSendRequest): Promise<OrderSend> {
  return sentOrThrow(await request<OrderSend>(`${base()}/${encodeURIComponent(id)}/send`, token, { method: 'POST', body: JSON.stringify(input) }),
    'DOCUMENT_SEND_FAILED')
}

/** How the order confirmation was (or will be) sent, oldest first. */
export async function listSalesOrderSends(token: string, id: string): Promise<OrderSend[]> {
  return (await request<OrderSend[] | null>(`${base()}/${encodeURIComponent(id)}/sends`, token)) ?? []
}

/** Cancels a planned email before it goes out. */
export function cancelSalesOrderSend(token: string, id: string, sendId: string): Promise<OrderSend> {
  return request<OrderSend>(`${base()}/${encodeURIComponent(id)}/sends/${encodeURIComponent(sendId)}`, token, { method: 'DELETE' })
}

/** The email the order confirmation is sent with unless changed. */
export function salesOrderEmail(token: string, id: string): Promise<DocumentEmailStart & { language: string; template_key?: 'order_document' }> {
  return request(`${base()}/${encodeURIComponent(id)}/email`, token)
}

export interface OrderBulkOutcome {
  id: string
  ok: boolean
  error_code?: string
}

/** Emails or marks as sent the selected orders' confirmations; each one's outcome, in order. */
export async function bulkSendSalesOrders(token: string, action: 'send' | 'mark-sent', ids: string[]): Promise<OrderBulkOutcome[]> {
  return (await request<OrderBulkOutcome[] | null>(`${base()}/bulk/${action}`, token,
    { method: 'POST', body: JSON.stringify({ ids, idempotency_key: newSendKey() }) })) ?? []
}

/** The selected orders' confirmations as PDFs in one zip, and the ones left out. */
export async function bulkSalesOrderPdfs(token: string, ids: string[]): Promise<{ zip: Blob; name: string; leftOut: string[] }> {
  const res = await fetch(`${base()}/bulk/pdf`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  const name = fileNameOf(res.headers.get('Content-Disposition'), 'orders.zip')
  const leftOut = (res.headers.get('X-Sales-Orders-Left-Out') ?? '').split(',').filter(Boolean)
  return { zip: await res.blob(), name, leftOut }
}

/** Picks the layout the order confirmation prints in; null is the shop's default. */
export async function setSalesOrderLayout(token: string, id: string, layoutId: string | null): Promise<void> {
  await request<null>(`${base()}/${encodeURIComponent(id)}/layout`, token, { method: 'PUT', body: JSON.stringify({ layout_id: layoutId }) })
}
