import type { DeliveryRecipient, DeliveryStop } from '../types'
import type { DeliveryRoute } from '../routeTypes'

// Google Maps takes an origin, a destination and up to this many stops in
// one link (destination included); a longer route is cut into parts, each
// starting where the one before ended.
export const MAX_STOPS_PER_LINK = 10

const MAPS_DIRECTIONS = 'https://www.google.com/maps/dir/'
const WHATSAPP = 'https://wa.me/'

// The address on one line, as a map search takes it.
export function addressLine(r: DeliveryRecipient): string {
  const join = (sep: string, ...parts: string[]) => parts.map(p => p.trim()).filter(Boolean).join(sep)
  return join(', ', join(' ', r.address_1, r.address_2), join(' ', r.postcode, r.city), r.country)
}

const compact = (postcode: string) => postcode.replace(/\s+/g, '').toUpperCase()

// The stops in time-slot order (any-time last), then by postcode: the
// order to drive in when no route planner is connected.
export function slotOrder(stops: readonly DeliveryStop[]): DeliveryStop[] {
  return [...stops].sort((a, b) => {
    if (!a.slot_start !== !b.slot_start) return a.slot_start ? -1 : 1
    if (a.slot_start !== b.slot_start) return a.slot_start < b.slot_start ? -1 : 1
    return compact(a.recipient.postcode).localeCompare(compact(b.recipient.postcode)) || a.number.localeCompare(b.number)
  })
}

// The stops in the planned route's order, the ones not placed on the map
// after them, and any the plan doesn't know (changed since) last in slot
// order.
export function plannedOrder(stops: readonly DeliveryStop[], route: DeliveryRoute): DeliveryStop[] {
  const byId = new Map(stops.map(s => [s.sales_order_id, s]))
  const out: DeliveryStop[] = []
  for (const r of [...route.stops, ...route.not_placed]) {
    const s = byId.get(r.sales_order_id)
    if (s) {
      out.push(s)
      byId.delete(r.sales_order_id)
    }
  }
  return [...out, ...slotOrder([...byId.values()])]
}

// Google Maps driving directions from origin through the addresses, in
// parts of at most MAX_STOPS_PER_LINK stops.
export function mapsLinks(origin: string, addresses: readonly string[]): string[] {
  const links: string[] = []
  let from = origin
  for (let i = 0; i < addresses.length; i += MAX_STOPS_PER_LINK) {
    const part = addresses.slice(i, i + MAX_STOPS_PER_LINK)
    const destination = part[part.length - 1]
    const qs = new URLSearchParams({ api: '1' })
    if (from) qs.set('origin', from)
    qs.set('destination', destination)
    if (part.length > 1) qs.set('waypoints', part.slice(0, -1).join('|'))
    qs.set('travelmode', 'driving')
    links.push(`${MAPS_DIRECTIONS}?${qs}`)
    from = destination
  }
  return links
}

// A WhatsApp link with the text: straight to the phone when it is written
// internationally (+31…, 0031…), else WhatsApp asks whom to send it to.
export function whatsappLink(phone: string, text: string): string {
  const p = phone.trim()
  const digits = p.replace(/\D/g, '')
  const international = p.startsWith('+') ? digits : p.startsWith('00') ? digits.slice(2) : ''
  return `${WHATSAPP}${international}?text=${encodeURIComponent(text)}`
}

// Whether whatsappLink goes straight to the phone.
export function isInternationalPhone(phone: string): boolean {
  const p = phone.trim()
  return (p.startsWith('+') || p.startsWith('00')) && p.replace(/\D/g, '').length > 4
}
