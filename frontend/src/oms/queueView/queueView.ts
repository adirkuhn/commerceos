import type { LocalDelivery } from '../../deliveries/types'

// The picking/packing queue views (backend view=): regular leaves frozen
// orders out, frozen lists only those by delivery appointment. all is
// what a shop without the Deliveries module (no cold chain) gets.
export type QueueView = 'all' | 'regular' | 'frozen'

interface Booked {
  sales_order: { local_delivery?: LocalDelivery | null }
}

export interface AppointmentGroup<T> {
  // "YYYY-MM-DD|09:00|22:00", or null for orders without an appointment.
  key: string | null
  delivery: LocalDelivery | null
  entries: T[]
}

// Splits a queue (already in appointment order) into one group per
// delivery day + slot, keeping that order; entries without an
// appointment go last.
export function groupByAppointment<T extends Booked>(entries: readonly T[]): AppointmentGroup<T>[] {
  const groups: AppointmentGroup<T>[] = []
  const byKey = new Map<string, AppointmentGroup<T>>()
  const unbooked: T[] = []
  for (const e of entries) {
    const d = e.sales_order.local_delivery
    if (!d?.date) {
      unbooked.push(e)
      continue
    }
    const key = `${d.date}|${d.slot_start}|${d.slot_end}`
    let g = byKey.get(key)
    if (!g) {
      g = { key, delivery: d, entries: [] }
      byKey.set(key, g)
      groups.push(g)
    }
    g.entries.push(e)
  }
  if (unbooked.length > 0) groups.push({ key: null, delivery: null, entries: unbooked })
  return groups
}
