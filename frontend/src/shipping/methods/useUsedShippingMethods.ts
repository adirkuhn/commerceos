import { useEffect, useState } from 'react'
import { listUsedShippingMethods } from '../../oms/api'
import type { UsedShippingMethod } from '../../oms/types'

// The shipping methods the shop's orders came in with. A failed read
// leaves the list empty: pickers then still take a typed method id.
export function useUsedShippingMethods(token: string): { methods: UsedShippingMethod[]; loading: boolean } {
  const [methods, setMethods] = useState<UsedShippingMethod[]>([])
  const [loading, setLoading] = useState(Boolean(token))
  useEffect(() => {
    if (!token) return
    let live = true
    listUsedShippingMethods(token)
      .then(list => { if (live) setMethods(list) })
      .catch(() => { if (live) setMethods([]) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token])
  return { methods, loading }
}
