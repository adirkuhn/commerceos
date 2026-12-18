import i18next from 'i18next'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { OrderQueue, QueueDayCount, QueueEntry, QueueTabCounts } from '../types'
import * as api from '../api'
import type { QueueParams } from '../api'
import type { QueueView } from '../queueView/queueView'
import { apiErrorText } from '../../api/apiErrorText'

// Locks change as people start/finish orders -- re-poll so "who has it and
// for how long" stays current without a manual refresh.
export const PACKING_QUEUE_POLL_MS = 30_000
export const QUEUE_PAGE_SIZE = 100

export interface UsePackingQueue {
  entries: QueueEntry[]
  // Every order of the view (the frozen view: of the day listed), loaded
  // or not.
  total: number
  // The regular / frozen tab counts (split views only).
  counts: QueueTabCounts | null
  // The frozen view's delivery days with their counts.
  days: QueueDayCount[] | null
  // The day the frozen view lists (a date, 'none' or 'all').
  listedDay: string | null
  loading: boolean
  error: string
  // More orders than loaded: loadMore reads the next page.
  hasMore: boolean
  loadMore: () => void
  refresh: () => Promise<void>
}

// What a queue list shows besides its entries: the server's counts and
// day chips, and the next page.
export type QueueSummary = Pick<UsePackingQueue, 'total' | 'counts' | 'days' | 'listedDay' | 'hasMore' | 'loadMore'>

type QueueFetcher = (token: string, params: QueueParams) => Promise<OrderQueue>

// view: see QueueView; 'all' (the default) is the whole queue. day: the
// frozen view's delivery day (see QueueParams).
export function usePackingQueue(token: string, view: QueueView = 'all', day: string | null = null): UsePackingQueue {
  return useOrderQueue(token, api.listPackingQueue, view, day)
}

// The picking screens' queue -- same shape, with in_packing set for orders
// packing has.
export function usePickingQueue(token: string, view: QueueView = 'all', day: string | null = null): UsePackingQueue {
  return useOrderQueue(token, api.listPickingQueue, view, day)
}

// Reads the queue a page at a time: counts and day chips come from the
// server, so they cover the whole queue, not only the pages loaded. Every
// poll re-reads the pages loaded so far.
function useOrderQueue(token: string, fetchQueue: QueueFetcher, view: QueueView, day: string | null): UsePackingQueue {
  const [pages, setPages] = useState(1)
  const [queue, setQueue] = useState<OrderQueue | null>(null)
  const [loading, setLoading] = useState(Boolean(token))
  const [error, setError] = useState('')
  // The latest read: an answer (or error) of an earlier one -- for a day
  // or view no longer chosen, or an older poll -- arrives too late and is
  // dropped, so a quick switch of day chips never shows the day left.
  const latest = useRef(0)

  const refresh = useCallback(async () => {
    if (!token) return
    const read = ++latest.current
    const current = () => read === latest.current
    try {
      const pageAnswers = await Promise.all(Array.from({ length: pages }, (_, i) => fetchQueue(token, {
        ...(i > 0 ? { page: i + 1 } : {}), perPage: QUEUE_PAGE_SIZE, view, ...(view === 'frozen' && day ? { day } : {}),
      })))
      // An order can move between pages while they are read: list it once.
      const seen = new Set<string>()
      if (!current()) return
      const entries = pageAnswers.flatMap(p => p.entries).filter(e => {
        if (seen.has(e.sales_order.id)) return false
        seen.add(e.sales_order.id)
        return true
      })
      setQueue({ ...pageAnswers[0], entries })
      setError('')
    } catch (err) {
      if (current()) setError(apiErrorText(err) ?? i18next.t('orders:errors.loadOrders'))
    } finally {
      if (current()) setLoading(false)
    }
  }, [token, fetchQueue, view, day, pages])

  // Switching view or day shows loading, not the other list, from page 1.
  useEffect(() => {
    setQueue(null)
    setPages(1)
    setLoading(Boolean(token))
  }, [token, view, day])

  useEffect(() => {
    refresh()
    const interval = setInterval(refresh, PACKING_QUEUE_POLL_MS)
    return () => clearInterval(interval)
  }, [refresh])

  const entries = queue?.entries ?? []
  const total = queue?.total ?? 0
  return {
    entries, total, loading, error, refresh,
    counts: queue?.counts ?? null,
    days: queue?.days ?? null,
    listedDay: queue?.date ?? null,
    hasMore: entries.length < total,
    loadMore: () => setPages(p => p + 1),
  }
}
