import { useEffect, useState } from 'react'
import { listVatCodes } from './api'
import { useVatCodesVersion } from './vatCodesVersion'

// The rate (basis points) of each of the shop's VAT codes, by id, any kind
// or state: what a saved line coded under it is taxed at. Empty until
// they are in, or when they cannot be read.
export function useVatRates(token: string): Map<string, number> {
  const [rates, setRates] = useState<Map<string, number>>(() => new Map())
  const version = useVatCodesVersion()
  useEffect(() => {
    let live = true
    listVatCodes(token)
      .then(all => { if (live) setRates(new Map(all.map(c => [c.id, c.rate_basis_points]))) })
      .catch(() => {})
    return () => { live = false }
  }, [token, version])
  return rates
}
