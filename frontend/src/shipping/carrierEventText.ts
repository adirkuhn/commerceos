import type { TFunction } from 'i18next'

// The carriers' own event codes read from real parcels (#407), by
// MyParcel carrier id: PostNL 1, DPD 4. Keys are looked up at runtime
// (kept by i18next-parser.config's keepRemoved).
export const CARRIER_EVENT_CODES: Record<number, { key: string; codes: readonly string[] }> = {
  1: { key: 'postnl', codes: ['A01', 'B01', 'J01', 'J05', 'K70', 'J02', 'I01'] },
  4: { key: 'dpd', codes: ['SHIPMENT', 'AT_SENDING_DEPOT', 'PickedUp', '15', 'BetweenDepots', 'Consolidation', '05', '02', '03', '14', '04', '23', '13'] },
}

// carrierEventText is a carrier's event in the reader's language; a code
// not known shows the carrier's own words.
export function carrierEventText(t: TFunction<'shipping'>, carrier: number, code: string, description: string): string {
  const known = CARRIER_EVENT_CODES[carrier]
  if (!known || !known.codes.includes(code)) return description || code
  return t(`carrierEvent.${known.key}.${code}` as 'carrierEvent.postnl.A01')
}
