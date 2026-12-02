import { encodeQuoteLines } from './quoteLines'
import { applyDiscount, listPrice } from '../pricelist/pricing'
import type { PriceListRow } from '../pricelist/types'
import type { QuoteInput, QuoteLine, SavedQuote } from './types'
import type { FreeLineValue } from '../documents/FreeLineRow'

// Moving between a saved quote (API) and the quote editor (URL).

/** The editor's URL params for a saved quote: its stored prices and discount. */
export function savedQuoteParams(q: SavedQuote): Record<string, string> {
  const params: Record<string, string> = {}
  if (q.discount_basis_points) params.discount = String(q.discount_basis_points / 100)
  const lines = encodeQuoteLines(q.lines.filter(l => l.sku_id).map(l => ({
    productId: l.product_id, skuId: l.sku_id, quantity: l.quantity, unitPrice: l.unit_price_minor_units,
    ...(l.vat_code_id && { vatCodeId: l.vat_code_id }), ...(l.ledger_account_id && { ledgerAccountId: l.ledger_account_id }),
  })))
  if (lines) params.lines = lines
  return params
}

/** Where a saved quote opens in the editor. */
export function savedQuotePath(q: SavedQuote): string {
  const qs = new URLSearchParams(savedQuoteParams(q)).toString()
  return `/quotes/${encodeURIComponent(q.id)}${qs ? `?${qs}` : ''}`
}

/** A free line as the editor holds it. */
export interface EditorFreeLine extends FreeLineValue {
  key: string
}

let freeKey = 0
export function newFreeLine(vatCodeId: string | null, ledgerAccountId: string | null = null): EditorFreeLine {
  freeKey += 1
  return { key: `free-${freeKey}`, description: '', quantity: 1, unitPrice: 0, vatCodeId, ledgerAccountId }
}

/** A saved quote's free lines, for the editor. */
export function freeLinesOf(q: SavedQuote): EditorFreeLine[] {
  return q.lines.filter(l => !l.sku_id).map(l => ({
    ...newFreeLine(l.vat_code_id ?? null), description: l.description ?? '', quantity: l.quantity, unitPrice: l.unit_price_minor_units,
    ledgerAccountId: l.ledger_account_id ?? null,
  }))
}

/** What the quote says besides its lines, as the editor holds it. */
export interface QuoteDetails {
  referenceText: string
  customerId: string | null
  // yyyy-mm-dd; validUntil '' for none.
  quoteDate: string
  validUntil: string
  pricesIncludeTax: boolean
  // null prints in the shop's default layout.
  layoutId?: string | null
}

/** A price moved between incl. and excl. VAT at rate (basis points). */
export function convertPrice(minor: number, rateBasisPoints: number, fromIncl: boolean, toIncl: boolean): number {
  if (fromIncl === toIncl) return minor
  return fromIncl ? Math.round(minor * 10000 / (10000 + rateBasisPoints)) : Math.round(minor * (10000 + rateBasisPoints) / 10000)
}

/** The discounted (sale) price of a row, in the quote's VAT mode. */
export function quotedListPrice(row: PriceListRow, discountPercent: number, shopIncl: boolean, quoteIncl: boolean): number {
  return convertPrice(applyDiscount(listPrice(row), discountPercent), row.tax_rate_basis_points, shopIncl, quoteIncl)
}

/**
 * What saving the editor sends: every line at the price it shows -- typed,
 * else the discounted (sale) price in the quote's VAT mode. A line whose
 * product is no longer listed is kept only if its price is known.
 */
export function buildQuoteInput(
  details: QuoteDetails, discountPercent: number, lines: QuoteLine[],
  rowBySku: ReadonlyMap<string, PriceListRow>, shopPricesIncludeTax: boolean, fallbackCurrency?: string,
  freeLines: EditorFreeLine[] = [],
): QuoteInput {
  const out = lines.flatMap(l => {
    const row = rowBySku.get(l.skuId)
    const price = l.unitPrice ?? (row ? quotedListPrice(row, discountPercent, shopPricesIncludeTax, details.pricesIncludeTax) : undefined)
    return price === undefined ? [] : [{
      product_id: l.productId, sku_id: l.skuId, quantity: l.quantity, unit_price_minor_units: price,
      ...(l.vatCodeId && { vat_code_id: l.vatCodeId }), ...(l.ledgerAccountId && { ledger_account_id: l.ledgerAccountId }),
    }]
  })
  const free = freeLines.map(l => ({
    description: l.description.trim(), vat_code_id: l.vatCodeId, quantity: l.quantity, unit_price_minor_units: l.unitPrice,
    ...(l.ledgerAccountId && { ledger_account_id: l.ledgerAccountId }),
  }))
  const all = [...out, ...free]
  const currency = lines.map(l => rowBySku.get(l.skuId)?.currency_code).find(Boolean) ?? (all.length ? fallbackCurrency : undefined)
  return {
    reference_text: details.referenceText.trim(), customer_id: details.customerId, quote_date: details.quoteDate,
    valid_until: details.validUntil || null, prices_include_tax: details.pricesIncludeTax,
    discount_basis_points: Math.round(discountPercent * 100), currency_code: currency || undefined, layout_id: details.layoutId ?? null, lines: all,
  }
}

export function savedQuoteInput(q: SavedQuote): QuoteInput {
  return {
    reference_text: q.reference_text, customer_id: q.customer?.id ?? null, quote_date: q.quote_date, valid_until: q.valid_until,
    prices_include_tax: q.prices_include_tax, discount_basis_points: q.discount_basis_points, currency_code: q.currency_code || undefined,
    layout_id: q.layout_id ?? null,
    lines: q.lines.map(l => l.sku_id
      ? {
        product_id: l.product_id, sku_id: l.sku_id, quantity: l.quantity, unit_price_minor_units: l.unit_price_minor_units,
        ...(l.vat_code_id && { vat_code_id: l.vat_code_id }), ...(l.ledger_account_id && { ledger_account_id: l.ledger_account_id }),
      }
      : {
        description: l.description ?? '', vat_code_id: l.vat_code_id ?? null, quantity: l.quantity, unit_price_minor_units: l.unit_price_minor_units,
        ...(l.ledger_account_id && { ledger_account_id: l.ledger_account_id }),
      }),
  }
}

/** Unsaved changes check; currency follows the lines, so it's left out. */
export function isSameQuote(a: QuoteInput, b: QuoteInput): boolean {
  const key = (q: QuoteInput) => JSON.stringify([q.reference_text, q.customer_id ?? null, q.quote_date, q.valid_until, q.prices_include_tax, q.discount_basis_points, q.layout_id ?? null,
    q.lines.map(l => [l.product_id ?? '', l.sku_id ?? '', l.description ?? '', l.vat_code_id ?? null, l.ledger_account_id ?? null, l.quantity, l.unit_price_minor_units])])
  return key(a) === key(b)
}

/**
 * Why the editor cannot be saved as it stands, or null: a product whose
 * price has not loaded yet (saving would drop the line), or a free line
 * still missing its description or VAT code.
 */
export function notSavableYet(lines: QuoteLine[], rowBySku: ReadonlyMap<string, PriceListRow>, freeLines: EditorFreeLine[]): 'pricesLoading' | 'freeLineIncomplete' | null {
  if (lines.some(l => l.unitPrice === undefined && !rowBySku.has(l.skuId))) return 'pricesLoading'
  if (freeLines.some(l => !l.description.trim() || !l.vatCodeId)) return 'freeLineIncomplete'
  return null
}
