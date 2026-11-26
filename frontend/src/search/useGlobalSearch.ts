import { useEffect, useState } from 'react'
import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import { globalSearch } from './api'
import type { GlobalSearchResult } from './types'

// Fewer letters than this match nearly everything; no call is made.
export const MIN_QUERY_LENGTH = 2
// How long typing pauses before searching.
export const SEARCH_PAUSE_MS = 200

export interface GlobalSearchState {
  result: GlobalSearchResult | null
  loading: boolean
  error: string
}

// Searches as the query settles; a newer query wins over a slower older one.
export function useGlobalSearch(token: string, query: string, limit?: number): GlobalSearchState {
  const [state, setState] = useState<GlobalSearchState>({ result: null, loading: false, error: '' })
  const trimmed = query.trim()

  useEffect(() => {
    if (trimmed.length < MIN_QUERY_LENGTH || !token) {
      setState({ result: null, loading: false, error: '' })
      return
    }
    let cancelled = false
    setState(s => ({ ...s, loading: true, error: '' }))
    const timer = setTimeout(() => {
      globalSearch(token, trimmed, limit)
        .then(result => { if (!cancelled) setState({ result, loading: false, error: '' }) })
        .catch(err => {
          if (!cancelled) setState({ result: null, loading: false, error: apiErrorText(err) ?? i18next.t('layout:ui.searchFailed') })
        })
    }, SEARCH_PAUSE_MS)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [token, trimmed, limit])

  return state
}
