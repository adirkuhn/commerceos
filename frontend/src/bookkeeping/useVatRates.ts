import { useEffect, useState } from 'react'
import { apiErrorText } from '../api/apiErrorText'
import { listVatCodes } from './api'
import { useVatCodesVersion } from './vatCodesVersion'

// The rate (basis points) of each of the shop's VAT codes, by id, any kind
// or state: what a saved line coded under it is taxed at. Empty until
// they are in, or when they cannot be read: error is then why ("" when
// unknown), for the screen to say so; null while all is well.
export function useVatRates(token: string): { rates: Map<string, number>; error: string | null } {
  const [rates, setRates] = useState<Map<string, number>>(() => new Map())
  const [error, setError] = useState<string | null>(null)
  const version = useVatCodesVersion()
  useEffect(() => {
    let live = true
    listVatCodes(token)
      .then(all => {
        if (!live) return
        setRates(new Map(all.map(c => [c.id, c.rate_basis_points])))
        setError(null)
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? '') })
    return () => { live = false }
  }, [token, version])
  return { rates, error }
}
