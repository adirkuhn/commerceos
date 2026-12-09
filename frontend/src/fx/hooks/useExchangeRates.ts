import i18next from 'i18next'
import { useState, useEffect, useCallback } from 'react'
import type { ExchangeRate } from '../types'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'

interface UseExchangeRates {
  // Per currency, the rate that applies today.
  rates: ExchangeRate[]
  baseCurrency: string
  date: string
  loading: boolean
  error: string | null
  refresh: () => Promise<void>
}

export function useExchangeRates(token: string): UseExchangeRates {
  const [rates, setRates] = useState<ExchangeRate[]>([])
  const [baseCurrency, setBaseCurrency] = useState('')
  const [date, setDate] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    if (!token) return
    setLoading(true)
    setError(null)
    try {
      const data = await api.listCurrentExchangeRates(token)
      setRates(data.rates)
      setBaseCurrency(data.base_currency)
      setDate(data.date)
    } catch (e) {
      setError(apiErrorText(e) ?? i18next.t('settings:unknownError'))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => { void load() }, [load])

  return { rates, baseCurrency, date, loading, error, refresh: load }
}
