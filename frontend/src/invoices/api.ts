import { codedRequest } from '../settings/codedRequest'
import { fetchPdf } from '../documents/pdf'
import { appEnv } from '../config/appEnv'
import type { DraftInput, Invoice, InvoiceListFilter, PaymentInput } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/invoices`

export function listInvoices(token: string, filter: InvoiceListFilter = {}): Promise<Invoice[]> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v) params.set(k, v)
  const qs = params.toString()
  return codedRequest<Invoice[]>('GET', qs ? `${base()}?${qs}` : base(), token)
}

export function getInvoice(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('GET', `${base()}/${encodeURIComponent(id)}`, token)
}

export function createInvoice(token: string, input: DraftInput): Promise<Invoice> {
  return codedRequest<Invoice>('POST', base(), token, input)
}

export function updateInvoice(token: string, id: string, input: DraftInput): Promise<Invoice> {
  return codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input)
}

export function deleteInvoice(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${base()}/${encodeURIComponent(id)}`, token)
}

export function issueInvoice(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/issue`, token)
}

// Makes a draft from a sales order; 409 INVOICE_ORDER_ALREADY_INVOICED.
export function invoiceSalesOrder(token: string, salesOrderId: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/from-order`, token, { sales_order_id: salesOrderId })
}

// Records money received (negative: paid back); returns the invoice.
export function recordPayment(token: string, id: string, input: PaymentInput): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/payments`, token, input)
}

export function deletePayment(token: string, id: string, paymentId: string): Promise<Invoice> {
  return codedRequest<Invoice>('DELETE', `${base()}/${encodeURIComponent(id)}/payments/${encodeURIComponent(paymentId)}`, token)
}

// Drafts a credit note for an issued invoice, its lines negated.
export function creditInvoice(token: string, id: string): Promise<Invoice> {
  return codedRequest<Invoice>('POST', `${base()}/${encodeURIComponent(id)}/credit-note`, token)
}

/** The invoice or credit note as a PDF, in its layout and language. */
export function invoicePdf(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${base()}/${encodeURIComponent(id)}/pdf`)
}

/** Emails an issued invoice or credit note with its PDF attached. */
export function sendInvoice(token: string, id: string, input: { to: string; subject: string; message: string }): Promise<void> {
  return codedRequest<void>('POST', `${base()}/${encodeURIComponent(id)}/send`, token, input)
}

/** Picks the layout an invoice prints in, also once issued; null is the shop's default. */
export function setInvoiceLayout(token: string, id: string, layoutId: string | null): Promise<Invoice> {
  return codedRequest<Invoice>('PUT', `${base()}/${encodeURIComponent(id)}/layout`, token, { layout_id: layoutId })
}
