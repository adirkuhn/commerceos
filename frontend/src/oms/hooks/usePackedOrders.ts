import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import type { PackedOrders } from '../types'
import * as api from '../api'
import type { PackedOrdersFilter } from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import { PACKING_QUEUE_POLL_MS } from './usePackingQueue'

const PAGE_SIZE = 200

interface UsePackedOrders {
  packed: PackedOrders | null
  loading: boolean
  error: string
  refresh: () => Promise<void>
}

// The packed orders the filter asks for, re-read like the queues so a
// label made elsewhere shows up. Asks nothing while !enabled.
export function usePackedOrders(token: string, filter: PackedOrdersFilter, enabled: boolean): UsePackedOrders {
  const { from = null, to = null, kind = null, q = null } = filter
  const [packed, setPacked] = useState<PackedOrders | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    if (!token || !enabled) return
    try {
      setPacked(await api.listPackedOrders(token, { from, to, kind, q, perPage: PAGE_SIZE }))
      setError('')
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('orders:errors.loadOrders'))
    } finally {
      setLoading(false)
    }
  }, [token, from, to, kind, q, enabled])

  useEffect(() => {
    setPacked(null)
    setLoading(Boolean(token) && enabled)
  }, [token, from, to, kind, q, enabled])

  useEffect(() => {
    if (!enabled) return
    refresh()
    const interval = setInterval(refresh, PACKING_QUEUE_POLL_MS)
    return () => clearInterval(interval)
  }, [refresh, enabled])

  return { packed, loading, error, refresh }
}
