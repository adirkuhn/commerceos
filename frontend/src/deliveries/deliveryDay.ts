import type { DeliveryRecipient, DeliveryStop, DeliveryStopLine } from './types'

// The day's packing list: each item's total over every stop, cold items
// first (they are packed last and loaded first), then by name.
export function packingTotals(stops: readonly DeliveryStop[]): DeliveryStopLine[] {
  const byItem = new Map<string, DeliveryStopLine>()
  for (const line of stops.flatMap(s => s.lines)) {
    const key = line.sku_code ? `sku:${line.sku_code}` : `name:${line.name}`
    const seen = byItem.get(key)
    if (seen) seen.quantity += line.quantity
    else byItem.set(key, { ...line })
  }
  return [...byItem.values()].sort((a, b) =>
    Number(b.cold_chain) - Number(a.cold_chain) || a.name.localeCompare(b.name))
}

// The recipient's address as the driver reads it: street, then postcode
// and city.
export function stopAddress(r: DeliveryRecipient): string[] {
  const join = (...parts: string[]) => parts.filter(Boolean).join(' ')
  return [join(r.address_1, r.address_2), join(r.postcode, r.city)].filter(Boolean)
}
