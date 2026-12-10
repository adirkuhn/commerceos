import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import * as deliveriesApi from './api'
import type { DeliverySettings } from './types'
import { apiErrorText } from '../api/apiErrorText'

const EMPTY: DeliverySettings = { own_delivery_methods: [], cold_chain_category_ids: [] }

export interface UseDeliverySettings {
  settings: DeliverySettings
  loading: boolean
  error: string | null
  // Saves both lists; rejects on failure so the form can show why.
  save: (next: DeliverySettings) => Promise<void>
}

// The shop's own-delivery settings: which shipping methods it delivers
// itself (no carrier label) and which categories travel cold.
export function useDeliverySettings(token: string): UseDeliverySettings {
  const [settings, setSettings] = useState<DeliverySettings>(EMPTY)
  const [loading, setLoading] = useState(Boolean(token))
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!token) return
    let cancelled = false
    setLoading(true)
    setError(null)
    deliveriesApi.getDeliverySettings(token)
      .then(result => { if (!cancelled) setSettings(result) })
      .catch(err => { if (!cancelled) setError(apiErrorText(err) ?? i18next.t('deliveries:settings.loadFailed')) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [token])

  const save = useCallback(async (next: DeliverySettings) => {
    setSettings(await deliveriesApi.updateDeliverySettings(token, next))
  }, [token])

  return { settings, loading, error, save }
}
