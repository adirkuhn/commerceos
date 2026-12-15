import { CodedApiError } from '../api/codedApiError'
import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { JournalSource, PostingProblem, PostingSourceType, PostingStatus } from './types'
import { entityPath, type EntityType } from '../entities/entityTypes'
import { transactionOnAccountPath } from '../bank/bankPaths'

const api = () => appEnv().VITE_API_BASE_URL

export function getPostingStatus(token: string): Promise<PostingStatus> {
  return codedRequest<PostingStatus>('GET', `${api()}/posting-status`, token)
}

/** Documents that could not be posted, oldest first. */
export function listPostingProblems(token: string): Promise<PostingProblem[]> {
  return codedRequest<PostingProblem[]>('GET', `${api()}/posting-problems`, token)
}

/** Tries the document again: the problem as it stands after, or null once it posted. */
export function retryPostingProblem(token: string, id: string): Promise<PostingProblem | null> {
  return codedRequest<PostingProblem | null>('POST', `${api()}/posting-problems/${encodeURIComponent(id)}/retry`, token)
}

/**
 * Asks for the documents not posted yet, or changed since they were last
 * looked at, to be posted in the background; full looks at every document.
 */
export async function requestPostingCatchUp(token: string, full = false): Promise<void> {
  const res = await fetch(`${api()}/posting-catch-up${full ? '?full=true' : ''}`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
  if (res.ok) return
  const envelope = await res.json().catch(() => null)
  throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
}

/** The record a document an entry was posted from is, for its card; null when it is none (or that cannot be told). */
export function sourceEntity(type: PostingSourceType, id: string, parentId?: string | null): { type: EntityType; id: string } | null {
  const of = (t: EntityType, recordId: string | null | undefined) => (recordId ? { type: t, id: recordId } : null)
  switch (type) {
    case 'sales_invoice': return of('invoice', id)
    case 'incoming_document': return of('incoming', id)
    case 'invoice_payment': return of('invoice', parentId)
    case 'incoming_payment': return of('incoming', parentId)
    case 'bank_transaction': return of('bank-transaction', id)
    // A day's stock movements have no page of their own: the stock valuation shows them.
    case 'stock_day': return null
    case 'fixed_asset': return of('fixed-asset', id)
    case 'asset_disposal': return of('fixed-asset', id)
    case 'asset_depreciation': return of('fixed-asset', parentId)
    // Never posted: listed only when one of its lines has no VAT code.
    case 'sales_order': return of('order', id)
  }
  return null
}

/** Where a document an entry was posted from is shown, or null when that cannot be told. */
export function sourcePath(type: PostingSourceType, id: string, parentId?: string | null): string | null {
  // A bank transaction's parent is its account: open it there straight away.
  if (type === 'bank_transaction' && parentId) return transactionOnAccountPath(parentId, id)
  const record = sourceEntity(type, id, parentId)
  return record ? entityPath(record.type, record.id) : null
}

export function entrySourcePath(source: JournalSource): string | null {
  return sourcePath(source.type, source.id, source.parent_id)
}

export function entrySourceEntity(source: JournalSource): { type: EntityType; id: string } | null {
  return sourceEntity(source.type, source.id, source.parent_id)
}
