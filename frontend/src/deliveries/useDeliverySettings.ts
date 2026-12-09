import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import * as deliveriesApi from './api'
import type { DeliverySettings } from './types'
import { apiErrorText } from '../api/apiErrorText'
import { isModuleOff } from '../modules/moduleOff'

const EMPTY: DeliverySettings = { own_delivery_methods: [], cold_chain_category_ids: [] }

export interface UseDeliverySettings {
  settings: DeliverySettings
  // False once the backend says the shop has the Deliveries module off:
  // then no order is an own delivery. True until then.
  enabled: boolean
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
  const [enabled, setEnabled] = useState(true)

  useEffect(() => {
    if (!token) return
    let cancelled = false
    setLoading(true)
    setError(null)
    deliveriesApi.getDeliverySettings(token)
      .then(result => { if (!cancelled) { setSettings(result); setEnabled(true) } })
      .catch(err => {
        if (cancelled) return
        if (isModuleOff(err)) setEnabled(false)
        else setError(apiErrorText(err) ?? i18next.t('deliveries:settings.loadFailed'))
      })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [token])

  const save = useCallback(async (next: DeliverySettings) => {
    setSettings(await deliveriesApi.updateDeliverySettings(token, next))
  }, [token])

  return { settings, enabled, loading, error, save }
}
