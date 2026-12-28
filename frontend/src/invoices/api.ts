import { codedRequest } from '../settings/codedRequest'
import { fetchPdf, fileNameOf } from '../documents/pdf'
import { appEnv } from '../config/appEnv'
import { CodedApiError } from '../api/codedApiError'
import type { BulkAction, BulkInput, BulkOutcome, DraftInput, ExternalInput, Invoice, InvoiceDuplicateSummary, InvoiceEmail, InvoiceListFilter, InvoicePage, InvoicePayment, InvoiceSend, OrderPayment, OrderTotalRepair, PastOrderOutcome, PastOrdersFilter, PastOrdersPreview, PaymentInput, Reminder, ReopenCheck, SendRequest } from './types'
import type { DuplicatePair } from '../dedupe/types'
import { saved } from '../entities/entityCache'
import { newSendKey, sentOrThrow } from '../documents/sendOnce'

const base = () => `${appEnv().VITE_API_BASE_URL}/invoices`

function listQuery(filter: InvoiceListFilter, page: number, perPage: number): string {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v) params.set(k, v)
  params.set('page', String(page))
  params.set('per_page', String(perPage))
  return `${base()}?${params}`
}

/** The newest invoices that match, as many as one request returns (200). */
export function listInvoices(token: string, filter: InvoiceListFilter = {}): Promise<Invoice[]> {
  return codedRequest<Invoice[]>('GET', listQuery(filter, 1, INVOICE_MAX_PER_PAGE), token)
}

export const INVOICE_MAX_PER_PAGE = 200
export const INVOICE_PAGE_SIZE = 50

/** One page of the invoices that match, newest first, with their total. */
export async function listInvoicePage(token: string, filter: InvoiceListFilter, page: number): Promise<InvoicePage> {
  const res = await fetch(listQuery(filter, page, INVOICE_PAGE_SIZE), { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

export function getInvoice(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('GET', `${base()}/${encodeURIComponent(id)}`, token)
}

export function createInvoice(token: string, input: DraftInput): Promise<Invoice> {
  return codedRequest<Invoice>('POST', base(), token, input)
}

export function updateInvoice(token: string, id: string, input: DraftInput): Promise<Invoice> {
  return saved('invoice', id)(codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input))
}

export function deleteInvoice(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${base()}/${encodeURIComponent(id)}`, token)
}

export function issueInvoice(token: string, id: string): Promise<Invoice> {
  return saved('invoice', id)(codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/issue`, token))
}

// Makes a draft from a sales order; 409 INVOICE_ORDER_ALREADY_INVOICED.
export function invoiceSalesOrder(token: string, salesOrderId: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/from-order`, token, { sales_order_id: salesOrderId })
}

// Records money received (negative: paid back); returns the invoice.
/** Which past orders without an invoice can be invoiced; writes nothing (#326). */
export function previewPastOrders(token: string, filter: PastOrdersFilter): Promise<PastOrdersPreview> {
  return codedRequest<PastOrdersPreview>('POST', `${base()}/from-orders/preview`, token, filter)
}

/** Invoices the orders, issued with their checkout payment; never emailed. */
export function invoicePastOrders(token: string, salesOrderIds: string[], includeFiledPeriods: boolean): Promise<PastOrderOutcome[]> {
  return codedRequest<PastOrderOutcome[]>('POST', `${base()}/from-orders`, token,
    { sales_order_ids: salesOrderIds, include_filed_periods: includeFiledPeriods })
}

export function recordPayment(token: string, id: string, input: PaymentInput): Promise<Invoice> {
  return saved('invoice', id)(codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/payments`, token, input))
}

export function deletePayment(token: string, id: string, paymentId: string): Promise<Invoice> {
  return saved('invoice', id)(codedRequest<Invoice>('DELETE', `${base()}/${encodeURIComponent(id)}/payments/${encodeURIComponent(paymentId)}`, token))
}

// Drafts a credit note for an issued invoice, its lines negated.
/** Whether an issued invoice can be reopened (Edit), else the code of why not. */
export function getInvoiceReopen(token: string, id: string): Promise<ReopenCheck> {
  return codedRequest<ReopenCheck>('GET', `${base()}/${encodeURIComponent(id)}/reopen`, token)
}

/** Takes an issued invoice nobody has seen yet back to a draft that keeps its number. */
export function reopenInvoice(token: string, id: string): Promise<Invoice> {
  return saved('invoice', id)(codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/reopen`, token))
}

export function creditInvoice(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/credit-note`, token)
}

/** "Make credit note" on an order refund the issued invoice still charges (#295): the draft credit note. */
export function makeRefundCreditNote(token: string, refundId: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${appEnv().VITE_API_BASE_URL}/sales-order-refunds/${encodeURIComponent(refundId)}/credit-note`, token)
}

/** The invoice or credit note as a PDF, in its layout and language. */
export function invoicePdf(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${base()}/${encodeURIComponent(id)}/pdf`)
}

/** Sends an issued invoice or credit note: emails it now or later, or marks it as sent. */
export async function sendInvoice(token: string, id: string, input: SendRequest): Promise<InvoiceSend> {
  return sentOrThrow(await codedRequest<InvoiceSend>('POST', `${base()}/${encodeURIComponent(id)}/send`, token, input), 'DOCUMENT_SEND_FAILED')
}

/** How the invoice was (or will be) sent, oldest first. */
export function listInvoiceSends(token: string, id: string): Promise<InvoiceSend[]> {
  return codedRequest<InvoiceSend[] | null>('GET', `${base()}/${encodeURIComponent(id)}/sends`, token).then(l => l ?? [])
}

/** Cancels a planned email before it goes out. */
export function cancelInvoiceSend(token: string, id: string, sendId: string): Promise<InvoiceSend> {
  return codedRequest<InvoiceSend>('DELETE', `${base()}/${encodeURIComponent(id)}/sends/${encodeURIComponent(sendId)}`, token)
}

/** The email the invoice is sent with unless changed. */
export function invoiceEmail(token: string, id: string): Promise<InvoiceEmail> {
  return codedRequest<InvoiceEmail>('GET', `${base()}/${encodeURIComponent(id)}/email`, token)
}

/** The issued invoice as a UBL file, its PDF inside. */
export function invoiceUbl(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${base()}/${encodeURIComponent(id)}/ubl`)
}

/** Picks the layout an invoice prints in, also once issued; null is the shop's default. */
// setInvoiceExchangeRate types in the rate a draft in another currency is
// issued at; null takes the rate of its issue date.
export function setInvoiceExchangeRate(token: string, id: string, rate: string | null): Promise<Invoice> {
  return codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}/exchange-rate`, token, { exchange_rate: rate })
}

export function setInvoiceLayout(token: string, id: string, layoutId: string | null): Promise<Invoice> {
  return codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}/layout`, token, { layout_id: layoutId })
}

// setInvoiceWorkflow moves an issued invoice or credit note to another
// workflow: its emails, reminders and sender from now on; null is the
// shop's default.
export function setInvoiceWorkflow(token: string, id: string, workflowId: string | null): Promise<Invoice> {
  return codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}/workflow`, token, { workflow_id: workflowId })
}

// invoiceOrderPayment is the payment of the order an issued invoice was
// made from, or why it was not recorded.
export async function invoiceOrderPayment(token: string, id: string): Promise<OrderPayment> {
  return codedRequest<OrderPayment>('GET', `${base()}/${encodeURIComponent(id)}/order-payment`, token)
}

// recordInvoiceOrderPayment records it, once it can be (ready).
export function recordInvoiceOrderPayment(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/order-payment`, token)
}

// An external invoice goes up as a form: its fields as JSON and the
// original, if one is picked.
async function externalRequest(method: 'POST' | 'PUT', url: string, token: string, input: ExternalInput, file: File | null, dropFile: boolean): Promise<Invoice> {
  const form = new FormData()
  form.set('invoice', JSON.stringify(input))
  if (file) form.set('file', file)
  if (dropFile) form.set('drop_file', 'true')
  const res = await fetch(url, { method, headers: { Authorization: `Bearer ${token}` }, body: form })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return envelope.data as Invoice
}

/** Records an invoice made elsewhere, issued at once with its own number. */
export function recordExternalInvoice(token: string, input: ExternalInput, file: File | null): Promise<Invoice> {
  return externalRequest('POST', `${base()}/external`, token, input, file, false)
}

/** Changes an external invoice until a payment is recorded; a file replaces the original. */
export function updateExternalInvoice(token: string, id: string, input: ExternalInput, file: File | null, dropFile: boolean): Promise<Invoice> {
  return externalRequest('PUT', `${base()}/${encodeURIComponent(id)}/external`, token, input, file, dropFile)
}

export function deleteExternalInvoice(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${base()}/${encodeURIComponent(id)}/external`, token)
}

/** An external invoice's original, as uploaded. */
export function externalOriginal(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${base()}/${encodeURIComponent(id)}/original`)
}

/** The payment reminders sent for the invoice, oldest first. */
export function listInvoiceReminders(token: string, id: string): Promise<Reminder[]> {
  return codedRequest<Reminder[] | null>('GET', `${base()}/${encodeURIComponent(id)}/reminders`, token).then(l => l ?? [])
}

/** Emails a payment reminder for an overdue invoice now, with its PDF. */
export function sendInvoiceReminder(token: string, id: string): Promise<Reminder> {
  return codedRequest<Reminder>('POST', `${base()}/${encodeURIComponent(id)}/reminders`, token)
}

/** The payment text an invoice being made would carry, before it is saved. */
export function previewInvoicePayment(token: string, input: DraftInput): Promise<InvoicePayment> {
  return codedRequest<InvoicePayment>('POST', `${base()}/payment-preview`, token, input)
}

/** The payment text under the invoice, as on its PDF. */
export function invoicePayment(token: string, id: string): Promise<InvoicePayment> {
  return codedRequest<InvoicePayment>('GET', `${base()}/${encodeURIComponent(id)}/payment`, token)
}

/** Runs one action over the selected invoices; each one's outcome, in order. */
export function bulkInvoices(token: string, action: BulkAction, input: BulkInput): Promise<BulkOutcome[]> {
  const sends = action === 'send' || action === 'mark-sent'
  return saved('invoice')(codedRequest<BulkOutcome[]>('POST', `${base()}/bulk/${action}`, token,
    sends ? { idempotency_key: newSendKey(), ...input } : input))
}

/** The selected invoices' PDFs in one zip, and the ones left out. */
export async function bulkInvoicePdfs(token: string, ids: string[]): Promise<{ zip: Blob; name: string; leftOut: string[] }> {
  const res = await fetch(`${base()}/bulk/pdf`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  const name = fileNameOf(res.headers.get('Content-Disposition'), 'invoices.zip')
  const leftOut = (res.headers.get('X-Invoices-Left-Out') ?? '').split(',').filter(Boolean)
  return { zip: await res.blob(), name, leftOut }
}

/** Every pair of invoices that look stored twice, the surest first. */
export function listInvoiceDuplicates(token: string): Promise<DuplicatePair<InvoiceDuplicateSummary>[]> {
  return codedRequest<DuplicatePair<InvoiceDuplicateSummary>[]>('GET', `${base()}/duplicates`, token)
}

/** Folds the duplicate into the invoice kept (keepId), then deletes it; both invoices' cards load afresh. */
export function mergeInvoices(token: string, keepId: string, duplicateId: string): Promise<Invoice> {
  return saved('invoice')(codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(keepId)}/merge`, token, { duplicate_id: duplicateId }))
}

/** The dry run: invoices made from an order that do not come to its total, and what the repair would do. Changes nothing. */
export function getOrderTotalRepair(token: string): Promise<OrderTotalRepair> {
  return codedRequest<OrderTotalRepair>('GET', `${base()}/order-total-repair`, token)
}

/** Repairs the invoices named (all the dry run would repair when none); each case says what was done. */
export function applyOrderTotalRepair(token: string, invoiceIds: string[]): Promise<OrderTotalRepair> {
  return codedRequest<OrderTotalRepair>('POST', `${base()}/order-total-repair`, token, { invoice_ids: invoiceIds })
}
