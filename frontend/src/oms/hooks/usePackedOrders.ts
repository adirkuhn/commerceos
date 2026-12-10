import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import type { PackedOrders } from '../types'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import { PACKING_QUEUE_POLL_MS } from './usePackingQueue'

const PAGE_SIZE = 200

interface UsePackedOrders {
  packed: PackedOrders | null
  loading: boolean
  error: string
  refresh: () => Promise<void>
}

// The orders packed on day (null: the shop's today), re-read like the
// queues so a label made elsewhere shows up. Asks nothing while !enabled.
export function usePackedOrders(token: string, day: string | null, enabled: boolean): UsePackedOrders {
  const [packed, setPacked] = useState<PackedOrders | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    if (!token || !enabled) return
    try {
      setPacked(await api.listPackedOrders(token, { day, perPage: PAGE_SIZE }))
      setError('')
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('orders:errors.loadOrders'))
    } finally {
      setLoading(false)
    }
  }, [token, day, enabled])

  useEffect(() => {
    setPacked(null)
    setLoading(Boolean(token) && enabled)
  }, [token, day, enabled])

  useEffect(() => {
    if (!enabled) return
    refresh()
    const interval = setInterval(refresh, PACKING_QUEUE_POLL_MS)
    return () => clearInterval(interval)
  }, [refresh, enabled])

  return { packed, loading, error, refresh }
}
