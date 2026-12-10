import type { LocalDelivery } from '../../deliveries/types'

// The picking/packing queue views (backend view=): regular leaves frozen
// orders out, frozen lists only those (delivered by the shop on an
// appointment) by delivery appointment. all is what a shop without the
// Deliveries module gets.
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

// The Frozen tab's day filter value for orders not booked yet.
export const NOT_SCHEDULED = 'none'

export interface AppointmentDay {
  // "YYYY-MM-DD", or NOT_SCHEDULED.
  day: string
  count: number
}

function dayOf(e: Booked): string {
  return e.sales_order.local_delivery?.date || NOT_SCHEDULED
}

// The delivery days in a frozen queue with how many orders each, earliest
// first, not-scheduled last -- the Frozen tab's day chips.
export function appointmentDays(entries: readonly Booked[]): AppointmentDay[] {
  const counts = new Map<string, number>()
  for (const e of entries) counts.set(dayOf(e), (counts.get(dayOf(e)) ?? 0) + 1)
  return [...counts.entries()]
    .map(([day, count]) => ({ day, count }))
    .sort((a, b) => a.day === NOT_SCHEDULED ? 1 : b.day === NOT_SCHEDULED ? -1 : a.day.localeCompare(b.day))
}

// The entries delivered on day (null: every day).
export function onAppointmentDay<T extends Booked>(entries: readonly T[], day: string | null): T[] {
  return day ? entries.filter(e => dayOf(e) === day) : [...entries]
}
