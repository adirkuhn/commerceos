import type { Courier } from '../deliveries/courierTypes'
import type { Carrier, ShippingProvider } from '../shipping/setup/types'

// Who packages are handed to: a courier of the shop or a carrier. The URL
// and the API name one as "courier:<id>" or "carrier:<key>".
export interface HandoverHandler {
  value: string
  kind: 'courier' | 'carrier'
  name: string
}

const COURIER = 'courier:'
const CARRIER = 'carrier:'

// The carriers labels are made for, with the label carrier ids each one's
// labels carry (backend: domain/shipping labelCarriers).
export const LABEL_CARRIERS: Readonly<Record<string, readonly number[]>> = {
  postnl: [1],
  dpd: [4],
  dhl: [9, 10, 11],
  ups: [12, 13],
  bpost: [2],
}

// The courier behind a courier handler; null for a carrier.
export function courierIdOf(h: HandoverHandler): string | null {
  return h.value.startsWith(COURIER) ? h.value.slice(COURIER.length) : null
}

export function courierHandler(c: Pick<Courier, 'id' | 'name'>): HandoverHandler {
  return { value: COURIER + c.id, kind: 'courier', name: c.name }
}

// Every handler the shop can hand over to: its active couriers, then the
// carriers its turned-on providers make labels for, in the carriers'
// order. The shop's own carriers have no labels of their own (they go out
// as own delivery), so they are not handlers.
export function handoverHandlers(couriers: Courier[], providers: ShippingProvider[], carriers: Carrier[]): HandoverHandler[] {
  const shipped = new Set(providers.filter(p => p.enabled).flatMap(p => p.carriers))
  const out = couriers.filter(c => c.active).map(courierHandler)
  for (const c of carriers) {
    if (c.built_in && shipped.has(c.key) && LABEL_CARRIERS[c.key]) out.push({ value: CARRIER + c.key, kind: 'carrier', name: c.name })
  }
  return out
}

// The handler a URL value names, among the known ones.
export function findHandler(handlers: HandoverHandler[], value: string | null): HandoverHandler | null {
  return handlers.find(h => h.value === value) ?? null
}

// Start of the local day, as the API's "since".
export function startOfToday(now: Date = new Date()): string {
  const d = new Date(now)
  d.setHours(0, 0, 0, 0)
  return d.toISOString()
}
