import i18next from 'i18next'
import { useEffect, useState } from 'react'
import * as deliveriesApi from './api'
import type { DeliveryDay } from './types'
import { apiErrorText } from '../api/apiErrorText'

export interface UseDeliveryDay {
  day: DeliveryDay | null
  loading: boolean
  error: string | null
}

// One day's own deliveries ("YYYY-MM-DD"); reloads when the day changes.
export function useDeliveryDay(token: string, date: string): UseDeliveryDay {
  const [day, setDay] = useState<DeliveryDay | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!token || !date) return
    let cancelled = false
    setLoading(true)
    setError(null)
    deliveriesApi.getDeliveryDay(token, date)
      .then(result => { if (!cancelled) setDay(result) })
      .catch(err => { if (!cancelled) { setDay(null); setError(apiErrorText(err) ?? i18next.t('deliveries:day.loadFailed')) } })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [token, date])

  return { day, loading, error }
}
