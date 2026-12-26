import { useEffect, useState } from 'react'
import { listRefundsToPay } from '../api'
import { onRefundsChanged } from './refundRoutes'

// How many refunds customers are still owed: the menu's count. Read again
// whenever a refund changes here; a failed read keeps the last count.
export function useRefundsToPayCount(token: string, enabled = true): number {
  const [count, setCount] = useState(0)
  useEffect(() => {
    if (!token || !enabled) return
    let live = true
    const load = () => {
      listRefundsToPay(token, { perPage: 1 })
        .then(list => { if (live) setCount(list.total) })
        .catch((err: unknown) => { console.warn('refunds to pay count', err) })
    }
    load()
    const off = onRefundsChanged(load)
    return () => { live = false; off() }
  }, [token, enabled])
  return count
}
