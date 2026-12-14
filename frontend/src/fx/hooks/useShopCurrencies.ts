import { useEffect, useState } from 'react'
import { listCurrentExchangeRates } from '../api'

// useShopCurrencies is the currencies the shop works in: its own currency
// and every currency it keeps an exchange rate for (Settings > Exchange
// rates), sorted. Empty until known or when they cannot be read.
export function useShopCurrencies(token: string): string[] {
  const [currencies, setCurrencies] = useState<string[]>([])
  useEffect(() => {
    let live = true
    if (!token) return
    listCurrentExchangeRates(token)
      .then(data => {
        if (!live) return
        const codes = new Set([data.base_currency, ...data.rates.map(r => r.currency_code)].filter(Boolean))
        setCurrencies([...codes].sort())
      })
      .catch(() => { /* unknown: the document's own currency stays the only choice */ })
    return () => { live = false }
  }, [token])
  return currencies
}
