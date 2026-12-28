import type { SKU } from '../pms/types'
import type { SKUCandidate } from '../pms/searchCandidates'

// What an item added while packing sells for today (#335): its sale price
// while the sale runs (through its end date), else its price.
export function sellingPrice(sku: Pick<SKU, 'price_minor_units' | 'sale_price_minor_units' | 'sale_end_date'>, today = new Date()): number {
  const sale = sku.sale_price_minor_units
  if (sale == null) return sku.price_minor_units
  if (sku.sale_end_date && sku.sale_end_date.slice(0, 10) < isoDate(today)) return sku.price_minor_units
  return sale
}

function isoDate(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

// A price in minor units as the price field shows it: "7.99".
export function priceText(minor: number): string {
  return (minor / 100).toFixed(2)
}

// The price field's text in minor units; NaN when it is not a price.
export function priceMinorOf(text: string): number {
  const n = Number(text.trim().replace(',', '.'))
  return text.trim() === '' ? 0 : Math.round(n * 100)
}

export interface AddedAs {
  freebie: boolean
  priceMinorUnits: number | undefined
}

// How an item is added: a new item at 0 is a freebie -- nothing is
// charged, so it is free, not a sale at nothing.
export function addedAs(freebie: boolean, priceMinor: number): AddedAs {
  if (freebie || priceMinor === 0) return { freebie: true, priceMinorUnits: undefined }
  return { freebie: false, priceMinorUnits: priceMinor }
}

// The one candidate a scanned or typed code names exactly (SKU code or
// barcode, case ignored), so it is picked without a list; null otherwise.
export function exactCandidate(code: string, candidates: SKUCandidate[]): SKUCandidate | null {
  const c = code.trim().toLowerCase()
  const hits = candidates.filter(x => x.sku.sku_code.toLowerCase() === c || (x.sku.barcode ?? '').toLowerCase() === c)
  return hits.length === 1 ? hits[0] : null
}
