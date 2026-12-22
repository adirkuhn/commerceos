import { codedRequest } from '../settings/codedRequest'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import type { DuplicatePair } from '../dedupe/types'
import type { BulkOutcome, IncomingDelivery, IncomingDocument, IncomingDuplicate, IncomingDuplicateSummary, IncomingFilter, IncomingInput, IncomingKind, IncomingReading, SupplierHints, SupplierSuggestion } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/incoming-documents`
const one = (id: string) => `${base()}/${encodeURIComponent(id)}`

export function listIncoming(token: string, filter: IncomingFilter = {}): Promise<IncomingDocument[]> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v) params.set(k, v)
  const qs = params.toString()
  return codedRequest<IncomingDocument[]>('GET', qs ? `${base()}?${qs}` : base(), token)
}

export function getIncoming(token: string, id: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('GET', one(id), token)
}

async function formRequest(url: string, token: string, form: FormData): Promise<IncomingDocument> {
  const res = await fetch(url, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return envelope.data as IncomingDocument
}

/** Starts a draft of a kind with the files dropped on it (one draft for all). */
export function createIncoming(token: string, kind: IncomingKind, files: File[]): Promise<IncomingDocument> {
  const form = new FormData()
  form.set('kind', kind)
  for (const f of files) form.append('file', f)
  return formRequest(base(), token, form)
}

/** Adds a file as a draft of a kind; when a document already holds the
 * very same file (uploaded or mailed before) nothing is stored again and
 * that document comes back, alreadyStored. */
export async function uploadIncoming(token: string, kind: IncomingKind, file: File): Promise<{ doc: IncomingDocument; alreadyStored: boolean }> {
  const form = new FormData()
  form.set('kind', kind)
  form.append('file', file)
  const res = await fetch(base(), { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { doc: envelope.data as IncomingDocument, alreadyStored: envelope.already_stored === true }
}

export function addIncomingFile(token: string, id: string, file: File): Promise<IncomingDocument> {
  const form = new FormData()
  form.set('file', file)
  return formRequest(`${one(id)}/attachments`, token, form)
}

export function deleteIncomingFile(token: string, id: string, attachmentId: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('DELETE', `${one(id)}/attachments/${encodeURIComponent(attachmentId)}`, token)
}

/** A file of a document, read with the session's token, and the name it
 * downloads as: "<supplier> <reference>.<ext>" once the document has both
 * (from Content-Disposition), else null to keep its own name. */
export async function fetchIncomingFile(token: string, id: string, attachmentId: string): Promise<{ blob: Blob; name: string | null }> {
  const res = await fetch(`${one(id)}/attachments/${encodeURIComponent(attachmentId)}`, { headers: { Authorization: `Bearer ${token}` } })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  return { blob: await res.blob(), name: dispositionName(res.headers?.get('Content-Disposition') ?? null) }
}

/** The file name of a Content-Disposition header: its UTF-8 filename* when
 * given, else its filename. */
export function dispositionName(header: string | null): string | null {
  if (!header) return null
  const star = /filename\*\s*=\s*([^']*)'[^']*'([^;]+)/i.exec(header)
  if (star) {
    try { return decodeURIComponent(star[2].trim()) } catch { /* fall back to filename */ }
  }
  const plain = /filename\s*=\s*(?:"((?:[^"\\]|\\.)*)"|([^;]+))/i.exec(header)
  if (!plain) return null
  const name = plain[1] !== undefined ? plain[1].replace(/\\(.)/g, '$1') : plain[2].trim()
  return name || null
}

/** Ignores the address a mailed draft came from (its mails become no
 * documents from now on) and deletes the draft. */
export function ignoreIncomingSender(token: string, id: string): Promise<void> {
  return codedRequest<void>('POST', `${one(id)}/ignore-sender`, token)
}

/** A small JPEG of the document's file (a PDF's first page or an image),
 * for its hover card; null when it has none (no such file, or it cannot be
 * made right now). */
export async function fetchIncomingThumbnail(token: string, id: string): Promise<Blob | null> {
  const res = await fetch(`${one(id)}/thumbnail`, { headers: { Authorization: `Bearer ${token}` } })
  if (res.status === 404 || res.status === 503) return null
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  return res.blob()
}

/** Reads a draft's file again in the background; the user's own changes stay. */
export function readIncomingAgain(token: string, id: string): Promise<IncomingReading> {
  return codedRequest<IncomingReading>('POST', `${one(id)}/read`, token)
}

/** Settles a new reading's other lines: take them, or keep the document's own. */
export function chooseReadLines(token: string, id: string, use: 'mine' | 'reading'): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(id)}/read/lines`, token, { use })
}

/**
 * Makes a supplier of what the file says about its sender; with
 * supplierId, one of the suggestions, the draft gets that one instead.
 */
export function supplierFromReading(token: string, id: string, supplierId?: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(id)}/supplier-from-reading`, token, supplierId ? { supplier_id: supplierId } : undefined)
}

/** Suppliers here with the name of the sender read, to suggest instead of a new one. */
export function supplierSuggestions(token: string, id: string): Promise<SupplierSuggestion[]> {
  return codedRequest<SupplierSuggestion[]>('GET', `${one(id)}/supplier-suggestions`, token)
}

export function supplierHints(token: string, supplierId: string, kind: IncomingKind): Promise<SupplierHints> {
  return codedRequest<SupplierHints>('GET', `${appEnv().VITE_API_BASE_URL}/incoming-supplier-hints/${encodeURIComponent(supplierId)}?kind=${kind}`, token)
}

export function updateIncoming(token: string, id: string, input: IncomingInput): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('PUT', one(id), token, input)
}

export function deleteIncoming(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', one(id), token)
}

// setIncomingExchangeRate types in the rate a draft in another currency is
// booked at; null takes the rate of its date.
export function setIncomingExchangeRate(token: string, id: string, rate: string | null): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('PUT', `${one(id)}/exchange-rate`, token, { exchange_rate: rate })
}

export function bookIncoming(token: string, id: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(id)}/book`, token)
}

export function reopenIncoming(token: string, id: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(id)}/reopen`, token)
}

export function recordIncomingPayment(token: string, id: string, input: { paid_on: string; amount_minor: number; note: string }): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(id)}/payments`, token, input)
}

export function deleteIncomingPayment(token: string, id: string, paymentId: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('DELETE', `${one(id)}/payments/${encodeURIComponent(paymentId)}`, token)
}

export function listIncomingDuplicates(token: string, id: string): Promise<IncomingDuplicate[]> {
  return codedRequest<IncomingDuplicate[]>('GET', `${one(id)}/duplicates`, token)
}

/** Every pair of documents that look stored twice, the surest first. */
export function listIncomingDocumentDuplicates(token: string): Promise<DuplicatePair<IncomingDuplicateSummary>[]> {
  return codedRequest<DuplicatePair<IncomingDuplicateSummary>[]>('GET', `${base()}/duplicates`, token)
}

/** Folds the duplicate into the document kept (keepId), then deletes it. */
export function mergeIncomingDocuments(token: string, keepId: string, duplicateId: string): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('POST', `${one(keepId)}/merge`, token, { duplicate_id: duplicateId })
}

/** Says the document and another one are two different documents: both
 * stay and the pair is no longer suggested as duplicates. */
export async function markIncomingNotDuplicate(token: string, id: string, otherId: string): Promise<void> {
  await codedRequest<void>('POST', `${one(id)}/not-duplicate`, token, { other_id: otherId })
}

/** The finished deliveries of the purchase order a document is the invoice of. */
export function listIncomingDeliveries(token: string, id: string): Promise<IncomingDelivery[]> {
  return codedRequest<IncomingDelivery[]>('GET', `${one(id)}/deliveries`, token)
}

/** Links a draft purchase order invoice to the delivery it is for; null unlinks it. */
export function setIncomingDelivery(token: string, id: string, deliveryId: string | null): Promise<IncomingDocument> {
  return codedRequest<IncomingDocument>('PUT', `${one(id)}/delivery`, token, { delivery_id: deliveryId })
}

export function bulkIncoming(token: string, action: 'delete' | 'book', ids: string[]): Promise<BulkOutcome[]> {
  return codedRequest<BulkOutcome[]>('POST', `${base()}/bulk/${action}`, token, { ids })
}
