import { useCallback, useEffect, useMemo, useState } from 'react'
import { listAssignments } from '../courierApi'
import type { Courier } from '../courierTypes'
import { useCouriers } from './useCouriers'

export interface OrderCouriers {
  couriers: Courier[]
  // order id -> name of the courier it is given to
  names: Map<string, string>
  // order id -> id of the courier it is given to
  courierOf: Map<string, string>
  refresh: () => void
}

// The couriers, and which one each listed order is given to. A failed read
// leaves the names out; the order list still works without them. Reads
// nothing while the shop has the Deliveries module off (enabled false).
export function useOrderCouriers(token: string, orderIds: string[], enabled: boolean): OrderCouriers {
  const couriers = useCouriers(enabled ? token : '').data
  const [byOrder, setByOrder] = useState<Map<string, string>>(new Map())
  const [version, setVersion] = useState(0)
  const key = orderIds.join(',')

  useEffect(() => {
    if (!enabled || !token || !key) {
      setByOrder(new Map())
      return
    }
    let live = true
    listAssignments(token, key.split(','))
      .then(list => { if (live) setByOrder(new Map(list.map(a => [a.sales_order_id, a.courier_id]))) })
      .catch(() => { if (live) setByOrder(new Map()) })
    return () => { live = false }
  }, [enabled, token, key, version])

  const names = useMemo(() => {
    const nameOf = new Map(couriers.map(c => [c.id, c.name]))
    const out = new Map<string, string>()
    byOrder.forEach((courierId, orderId) => { const n = nameOf.get(courierId); if (n) out.set(orderId, n) })
    return out
  }, [byOrder, couriers])

  const refresh = useCallback(() => setVersion(v => v + 1), [])
  return { couriers, names, courierOf: byOrder, refresh }
}
