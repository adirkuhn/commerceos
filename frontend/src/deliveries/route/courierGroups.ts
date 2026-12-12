import type { Courier } from '../courierTypes'
import type { DeliveryStop } from '../types'

// The ?courier= value for the stops no courier has.
export const NO_COURIER = 'none'

export interface CourierGroup {
  // null: the stops no courier has.
  courier: Courier | null
  stops: DeliveryStop[]
}

// The day's stops per courier (by name), the ones without a courier last.
// filter is the ?courier= value: '' every group, NO_COURIER only the
// unassigned, else that courier's.
export function courierGroups(stops: readonly DeliveryStop[], courierOf: ReadonlyMap<string, string>, couriers: readonly Courier[], filter = ''): CourierGroup[] {
  const byId = new Map(couriers.map(c => [c.id, c]))
  const groups = new Map<string, CourierGroup>()
  const none: CourierGroup = { courier: null, stops: [] }
  for (const s of stops) {
    const c = byId.get(courierOf.get(s.sales_order_id) ?? '')
    if (!c) {
      none.stops.push(s)
      continue
    }
    const g = groups.get(c.id) ?? { courier: c, stops: [] }
    g.stops.push(s)
    groups.set(c.id, g)
  }
  const all = [...[...groups.values()].sort((a, b) => a.courier!.name.localeCompare(b.courier!.name)), ...(none.stops.length ? [none] : [])]
  if (!filter) return all
  return all.filter(g => (filter === NO_COURIER ? g.courier === null : g.courier?.id === filter))
}
