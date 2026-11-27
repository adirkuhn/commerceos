import { useEffect, useState } from 'react'
import { listVatCodes } from './api'
import type { VatCode } from './types'

// The shop's active sales VAT codes -- what products and order lines are
// sold at -- and the default one. loading is true until they are in.
export function useSalesVatCodes(token: string) {
  const [codes, setCodes] = useState<VatCode[]>([])
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let live = true
    listVatCodes(token)
      .then(all => { if (live) setCodes(all.filter(c => c.kind === 'sales' && c.active)) })
      .catch(() => { if (live) setCodes([]) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token])
  return { codes, defaultCode: codes.find(c => c.is_default) ?? null, loading }
}
