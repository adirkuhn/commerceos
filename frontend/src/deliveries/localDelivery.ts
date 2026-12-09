import type { LocalDelivery } from './types'

type SlotOnly = Pick<LocalDelivery, 'slot_start' | 'slot_end'>

// "09:00–22:00", or "" when no range was booked.
export function deliverySlotText(d: SlotOnly): string {
  if (!d.slot_start && !d.slot_end) return ''
  return `${d.slot_start}–${d.slot_end}`
}

// A booked day ("YYYY-MM-DD", a calendar day) as a short weekday + date
// in the admin language: "Sat, Dec 12" / "za 12 dec". Read as UTC so the
// day never shifts with the browser's timezone.
export function deliveryDayText(date: string, language: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!m) return date
  const day = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])))
  return new Intl.DateTimeFormat(language, { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' })
    .format(day).replace(/\./g, '')
}

// "Sat, Dec 12, 09:00–22:00": what an own-delivery order shows instead of
// a carrier label.
export function ownDeliveryText(d: LocalDelivery, language: string): string {
  const day = deliveryDayText(d.date, language)
  const slot = deliverySlotText(d)
  return slot ? `${day}, ${slot}` : day
}

interface OrderShipping {
  local_delivery?: LocalDelivery | null
  shipping_method?: string
}

// Whether the shop delivers the order itself: it has a booked delivery,
// or its shipping method is one of the shop's own-delivery methods. Same
// rule as the backend's SalesOrder.IsOwnDelivery.
export function isOwnDelivery(order: OrderShipping, ownDeliveryMethods: readonly string[]): boolean {
  if (order.local_delivery) return true
  return Boolean(order.shipping_method) && ownDeliveryMethods.includes(order.shipping_method as string)
}
