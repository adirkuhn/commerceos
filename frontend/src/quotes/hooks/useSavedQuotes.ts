import { useLatestRequest, type RequestState } from '../../purchaseplanning/hooks/useLatestRequest'
import { getQuote, listQuotes } from '../quotesApi'
import type { QuoteStatus, SavedQuote, SavedQuotePage } from '../types'

export function useSavedQuote(token: string, id: string | null): RequestState<SavedQuote> {
  return useLatestRequest(token, id ?? '', t => getQuote(t, id as string), id !== null)
}

export function useSavedQuotes(token: string, query: { page: number; perPage: number; search: string; status?: QuoteStatus }): RequestState<SavedQuotePage> {
  const { page, perPage, search, status } = query
  return useLatestRequest(token, JSON.stringify([page, perPage, search, status]), t => listQuotes(t, { page, perPage, search, status }))
}
