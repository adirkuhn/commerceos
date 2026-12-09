import { useCallback, useEffect, useMemo, useState } from 'react'
import { listAssignments } from '../courierApi'
import type { Courier } from '../courierTypes'
import { useCouriers } from './useCouriers'

export interface OrderCouriers {
  couriers: Courier[]
  // order id -> name of the courier it is given to
  names: Map<string, string>
  refresh: () => void
}

// The couriers, and which one each listed order is given to. A failed read
// leaves the names out; the order list still works without them.
export function useOrderCouriers(token: string, orderIds: string[]): OrderCouriers {
  const couriers = useCouriers(token).data
  const [byOrder, setByOrder] = useState<Map<string, string>>(new Map())
  const [version, setVersion] = useState(0)
  const key = orderIds.join(',')

  useEffect(() => {
    if (!token || !key) {
      setByOrder(new Map())
      return
    }
    let live = true
    listAssignments(token, key.split(','))
      .then(list => { if (live) setByOrder(new Map(list.map(a => [a.sales_order_id, a.courier_id]))) })
      .catch(() => { if (live) setByOrder(new Map()) })
    return () => { live = false }
  }, [token, key, version])

  const names = useMemo(() => {
    const nameOf = new Map(couriers.map(c => [c.id, c.name]))
    const out = new Map<string, string>()
    byOrder.forEach((courierId, orderId) => { const n = nameOf.get(courierId); if (n) out.set(orderId, n) })
    return out
  }, [byOrder, couriers])

  const refresh = useCallback(() => setVersion(v => v + 1), [])
  return { couriers, names, refresh }
}
