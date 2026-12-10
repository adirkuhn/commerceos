import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import type { OrderQueue, QueueEntry } from '../types'
import * as api from '../api'
import type { QueueView } from '../queueView/queueView'
import { apiErrorText } from '../../api/apiErrorText'

// Locks change as people start/finish orders -- re-poll so "who has it and
// for how long" stays current without a manual refresh.
export const PACKING_QUEUE_POLL_MS = 30_000
const QUEUE_PAGE_SIZE = 100

interface UsePackingQueue {
  entries: QueueEntry[]
  loading: boolean
  error: string
  refresh: () => Promise<void>
}

type QueueFetcher = (token: string, params: { perPage: number; view: QueueView }) => Promise<OrderQueue>

// view: see QueueView; 'all' (the default) is the whole queue.
export function usePackingQueue(token: string, view: QueueView = 'all'): UsePackingQueue {
  return useOrderQueue(token, api.listPackingQueue, view)
}

// The picking screens' queue -- same shape, with in_packing set for orders
// packing has.
export function usePickingQueue(token: string, view: QueueView = 'all'): UsePackingQueue {
  return useOrderQueue(token, api.listPickingQueue, view)
}

function useOrderQueue(token: string, fetchQueue: QueueFetcher, view: QueueView): UsePackingQueue {
  const [entries, setEntries] = useState<QueueEntry[]>([])
  const [loading, setLoading] = useState(Boolean(token))
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    if (!token) return
    try {
      const queue = await fetchQueue(token, { perPage: QUEUE_PAGE_SIZE, view })
      setEntries(queue.entries)
      setError('')
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('orders:errors.loadOrders'))
    } finally {
      setLoading(false)
    }
  }, [token, fetchQueue, view])

  // Switching view shows loading, not the other view's orders.
  useEffect(() => {
    setEntries([])
    setLoading(Boolean(token))
  }, [token, view])

  useEffect(() => {
    refresh()
    const interval = setInterval(refresh, PACKING_QUEUE_POLL_MS)
    return () => clearInterval(interval)
  }, [refresh])

  return { entries, loading, error, refresh }
}
