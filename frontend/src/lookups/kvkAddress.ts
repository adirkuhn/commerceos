import type { KvkAddress } from './types'

// The address fields a customer or supplier form keeps, as KVK fills them.
export interface KvkAddressFill {
  address_1?: string
  postcode?: string
  city?: string
  country?: string
}

/** The street and house number on one line, e.g. "Voorbeeldstraat 1a". */
export function kvkStreetLine(a: KvkAddress): string {
  return [a.street, a.house_number].filter(Boolean).join(' ')
}

/** What KVK knows of a business's address, in a form's address fields:
 * only the fields KVK has, so a form keeps whatever KVK lacks. */
export function kvkAddressFill(a: KvkAddress): KvkAddressFill {
  const fill: KvkAddressFill = {}
  const street = kvkStreetLine(a)
  if (street) fill.address_1 = street
  if (a.postal_code) fill.postcode = a.postal_code
  if (a.city) fill.city = a.city
  if (a.country) fill.country = a.country
  return fill
}
