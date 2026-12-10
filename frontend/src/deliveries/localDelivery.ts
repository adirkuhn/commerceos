import { formatShortCalendarDay } from '../format/calendarDay'
import type { LocalDelivery } from './types'

type SlotOnly = Pick<LocalDelivery, 'slot_start' | 'slot_end'>

// "09:00–22:00", or "" when no range was booked.
export function deliverySlotText(d: SlotOnly): string {
  if (!d.slot_start && !d.slot_end) return ''
  return `${d.slot_start}–${d.slot_end}`
}

// A booked day ("YYYY-MM-DD") as "Sat, Dec 12" / "za 12 dec".
export function deliveryDayText(date: string, language: string): string {
  return formatShortCalendarDay(date, language)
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
