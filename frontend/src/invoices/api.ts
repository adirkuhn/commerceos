import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { DraftInput, Invoice, InvoiceListFilter } from './types'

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
