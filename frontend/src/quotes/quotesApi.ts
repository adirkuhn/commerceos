import { CodedApiError } from '../api/codedApiError'
import type { ConvertQuoteResult, QuoteAnswering, QuoteBulkAction, QuoteBulkOutcome, QuoteEmail, QuoteInput, QuoteSend, QuoteStatus, QuoteStockCheck, SavedQuote, SavedQuotePage, SavedQuoteSummary } from './types'
import type { DocumentSendRequest } from '../documents/DocumentSendForm'
import { appEnv } from '../config/appEnv'
import { fetchPdf } from '../documents/pdf'
import { saved } from '../entities/entityCache'
import { newSendKey, sentOrThrow } from '../documents/sendOnce'
import type { PublicQuote } from '../quoteonline/api'

interface Envelope<T> {
  data: T | null
  meta?: { total: number }
  error: { code: string; message: string } | null
}

const base = () => appEnv().VITE_API_BASE_URL

async function call<T>(token: string, path: string, init: RequestInit = {}): Promise<Envelope<T>> {
  const res = await fetch(`${base()}${path}`, {
    ...init,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
  })
  if (res.status === 204) return { data: null, error: null }
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body
}

export async function listQuotes(token: string, query: { page?: number; perPage?: number; search?: string; status?: QuoteStatus }): Promise<SavedQuotePage> {
  const qs = new URLSearchParams()
  if (query.page) qs.set('page', String(query.page))
  if (query.perPage) qs.set('per_page', String(query.perPage))
  if (query.search) qs.set('search', query.search)
  if (query.status) qs.set('status', query.status)
  const params = qs.toString()
  const body = await call<SavedQuoteSummary[]>(token, `/quotes${params ? `?${params}` : ''}`)
  return { quotes: body.data ?? [], total: body.meta?.total ?? 0 }
}

export async function getQuote(token: string, id: string): Promise<SavedQuote> {
  return (await call<SavedQuote>(token, `/quotes/${id}`)).data as SavedQuote
}

export async function createQuote(token: string, input: QuoteInput): Promise<SavedQuote> {
  return (await call<SavedQuote>(token, '/quotes', { method: 'POST', body: JSON.stringify(input) })).data as SavedQuote
}

export async function updateQuote(token: string, id: string, input: QuoteInput): Promise<SavedQuote> {
  return (await saved('quote', id)(call<SavedQuote>(token, `/quotes/${id}`, { method: 'PUT', body: JSON.stringify(input) }))).data as SavedQuote
}

/** Makes a draft final: it takes the shop's next quote number. */
export async function finaliseQuote(token: string, id: string): Promise<SavedQuote> {
  return (await saved('quote', id)(call<SavedQuote>(token, `/quotes/${id}/finalise`, { method: 'POST' }))).data as SavedQuote
}

export async function deleteQuote(token: string, id: string): Promise<void> {
  await call<null>(token, `/quotes/${id}`, { method: 'DELETE' })
}

/** Which lines the warehouse can't fully cover right now (nothing is taken). */
export async function checkQuoteStock(token: string, id: string, warehouseId: string): Promise<QuoteStockCheck> {
  return (await call<QuoteStockCheck>(token, `/quotes/${id}/stock-check?warehouse_id=${encodeURIComponent(warehouseId)}`)).data as QuoteStockCheck
}

/** A processing sales order from the quote; short lines send it to Stock issues. */
export async function convertQuote(token: string, id: string, input: { warehouse_id: string; number?: string; shipping_address_id?: string }): Promise<ConvertQuoteResult> {
  return (await call<ConvertQuoteResult>(token, `/quotes/${id}/sales-orders`, { method: 'POST', body: JSON.stringify(input) })).data as ConvertQuoteResult
}

/** The quote as a PDF, in its layout and the customer's language. */
export function quotePdf(token: string, id: string): Promise<Blob> {
  return fetchPdf(token, `${appEnv().VITE_API_BASE_URL}/quotes/${id}/pdf`)
}

/** Sends a final quote: emails it now or later, or marks it as sent. */
export async function sendQuote(token: string, id: string, input: DocumentSendRequest & { online?: boolean }): Promise<QuoteSend> {
  return sentOrThrow((await saved('quote', id)(call<QuoteSend>(token, `/quotes/${id}/send`, { method: 'POST', body: JSON.stringify(input) }))).data as QuoteSend,
    'DOCUMENT_SEND_FAILED')
}

/** How the quote was (or will be) sent, oldest first. */
export async function listQuoteSends(token: string, id: string): Promise<QuoteSend[]> {
  return (await call<QuoteSend[]>(token, `/quotes/${id}/sends`)).data ?? []
}

/** Cancels a planned email before it goes out. */
export async function cancelQuoteSend(token: string, id: string, sendId: string): Promise<QuoteSend> {
  return (await call<QuoteSend>(token, `/quotes/${id}/sends/${encodeURIComponent(sendId)}`, { method: 'DELETE' })).data as QuoteSend
}

/** The email the quote is sent with unless changed; online, the one to answer it online ({link} filled in when it goes out). */
export async function quoteEmail(token: string, id: string, online = false): Promise<QuoteEmail> {
  return (await call<QuoteEmail>(token, `/quotes/${id}/email${online ? '?online=true' : ''}`)).data as QuoteEmail
}

/** Where the quote stands online. */
export async function quoteAnswering(token: string, id: string): Promise<QuoteAnswering> {
  return (await call<QuoteAnswering>(token, `/quotes/${id}/answering`)).data as QuoteAnswering
}

/** The page the quote's link opens, as its customer sees it. */
export async function previewQuoteOnline(token: string, id: string): Promise<PublicQuote> {
  return (await call<PublicQuote>(token, `/quotes/${id}/online-view`)).data as PublicQuote
}

/** Signs a final quote for the shop before sending it (signature: a PNG data URL). */
export async function signQuoteAsShop(token: string, id: string, name: string, signature: string): Promise<QuoteAnswering> {
  return (await call<QuoteAnswering>(token, `/quotes/${id}/shop-signature`, { method: 'POST', body: JSON.stringify({ name, signature }) })).data as QuoteAnswering
}

/** Runs one action over the selected quotes; each one's outcome, in order. */
export async function bulkQuotes(token: string, action: QuoteBulkAction, input: { ids: string[]; finalise_drafts?: boolean }): Promise<QuoteBulkOutcome[]> {
  // A send run carries its own key: the run sends each quote once.
  const body = action === 'send' || action === 'mark-sent' ? { idempotency_key: newSendKey(), ...input } : input
  return (await saved('quote')(call<QuoteBulkOutcome[]>(token, `/quotes/bulk/${action}`, { method: 'POST', body: JSON.stringify(body) }))).data ?? []
}

/** The selected quotes' PDFs in one zip, and the ones left out. */
export async function bulkQuotePdfs(token: string, ids: string[]): Promise<{ zip: Blob; name: string; leftOut: string[] }> {
  const res = await fetch(`${base()}/quotes/bulk/pdf`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  const name = /filename="?([^";]+)"?/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'quotes.zip'
  const leftOut = (res.headers.get('X-Quotes-Left-Out') ?? '').split(',').filter(Boolean)
  return { zip: await res.blob(), name, leftOut }
}
