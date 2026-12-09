import { useEffect, useState } from 'react'
import { getTenantSettings } from '../../settings/api'

// useShopCurrency is the shop's own currency, the one its books are kept
// in; null until known (or when it cannot be read). needed false skips
// asking, such as for a document that keeps no exchange rate.
export function useShopCurrency(token: string, needed = true): string | null {
  const [currency, setCurrency] = useState<string | null>(null)
  useEffect(() => {
    let live = true
    if (!token || !needed) return
    getTenantSettings(token)
      .then(s => { if (live) setCurrency(s.default_currency || 'EUR') })
      .catch(() => { /* unknown: the rate box stays hidden */ })
    return () => { live = false }
  }, [token, needed])
  return currency
}
