import i18next from 'i18next'
import { useCallback, useEffect, useState } from 'react'
import { apiErrorText } from '../../api/apiErrorText'
import * as api from './api'
import type { Carrier, MethodMapping, ShippingProvider } from './types'

export interface ShippingSetup {
  carriers: Carrier[]
  providers: ShippingProvider[]
  mappings: MethodMapping[]
  loading: boolean
  error: string
  // Reads everything again, keeping what is on screen until it arrives.
  refresh: () => void
}

// The Shipping module's setup: carriers, providers and method mappings.
export function useShippingSetup(token: string): ShippingSetup {
  const [carriers, setCarriers] = useState<Carrier[]>([])
  const [providers, setProviders] = useState<ShippingProvider[]>([])
  const [mappings, setMappings] = useState<MethodMapping[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [tick, setTick] = useState(0)

  useEffect(() => {
    if (!token) return
    let live = true
    Promise.all([api.listCarriers(token), api.listShippingProviders(token), api.listMethodMappings(token)])
      .then(([c, p, m]) => {
        if (!live) return
        setCarriers(c)
        setProviders(p)
        setMappings(m)
        setError('')
      })
      .catch(err => { if (live) setError(apiErrorText(err) ?? i18next.t('ui:errors.load')) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token, tick])

  const refresh = useCallback(() => setTick(n => n + 1), [])
  return { carriers, providers, mappings, loading, error, refresh }
}
