import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import * as api from '../courierApi'
import type { Courier, CourierStatement, Payout, PayoutList } from '../courierTypes'
import { PAYOUTS_PER_PAGE } from '../payout'
import { apiErrorText } from '../../api/apiErrorText'

interface Loaded<T> {
  data: T
  loading: boolean
  error: string | null
  refresh: () => void
}

// Loads fetcher() whenever its inputs (deps) change; refresh loads again.
function useLoad<T>(initial: T, fetcher: (() => Promise<T>) | null, failText: string, deps: unknown[]): Loaded<T> {
  const [data, setData] = useState<T>(initial)
  const [loading, setLoading] = useState(Boolean(fetcher))
  const [error, setError] = useState<string | null>(null)
  const [version, setVersion] = useState(0)

  useEffect(() => {
    if (!fetcher) return
    let cancelled = false
    setLoading(true)
    setError(null)
    fetcher()
      .then(result => { if (!cancelled) setData(result) })
      .catch(err => { if (!cancelled) setError(apiErrorText(err) ?? failText) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [...deps, version])

  const refresh = useCallback(() => setVersion(v => v + 1), [])
  return { data, loading, error, refresh }
}

export function useCouriers(token: string): Loaded<Courier[]> {
  return useLoad<Courier[]>([], token ? () => api.listCouriers(token) : null, i18next.t('deliveries:couriers.loadFailed'), [token])
}

export function useCourier(token: string, courierId: string | null): Loaded<Courier | null> {
  return useLoad<Courier | null>(null, token && courierId ? () => api.getCourier(token, courierId) : null,
    i18next.t('deliveries:couriers.loadFailed'), [token, courierId])
}

export function useCourierStatement(token: string, courierId: string, from: string, to: string): Loaded<CourierStatement | null> {
  return useLoad<CourierStatement | null>(null, token && from && to ? () => api.getCourierStatement(token, courierId, from, to) : null,
    i18next.t('deliveries:couriers.statement.loadFailed'), [token, courierId, from, to])
}

// One page (1-based) of the courier's payments, newest first.
export function useCourierPayouts(token: string, courierId: string, page: number): Loaded<PayoutList> {
  return useLoad<PayoutList>({ items: [], total: 0 }, token ? () => api.listCourierPayouts(token, courierId, page, PAYOUTS_PER_PAGE) : null,
    i18next.t('deliveries:couriers.payouts.loadFailed'), [token, courierId, page])
}

export function usePayout(token: string, payoutId: string): Loaded<Payout | null> {
  return useLoad<Payout | null>(null, token && payoutId ? () => api.getPayout(token, payoutId) : null,
    i18next.t('deliveries:couriers.payout.loadFailed'), [token, payoutId])
}
