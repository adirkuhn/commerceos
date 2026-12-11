import type { PriceListRow } from '../../pricelist/types'
import type { Address, CreateSalesOrderInput, SalesOrderStatus } from '../types'

// The admin's new-order form as plain data: lines, shipping cost, an extra
// fee, and the totals the server stores as sent. The VAT split is the same
// as backend oms.PriceLine/OrderTotals (and quote -> order), so an order
// typed here and one converted from a quote add up the same way. Money is
// integer minor units.

export interface DraftLine {
  key: string
  skuId: string
  label: string
  skuCode: string
  quantity: number
  unitPrice: number
  taxRateBasisPoints: number
  // The product has no VAT rate configured -- worth a warning, not 0% silently.
  vatMissing: boolean
  available: number
  // A free line has no product: label is what is billed, at vatCodeId; it
  // is never stocked or picked.
  free?: boolean
  // A free line's VAT code; on a product line, a code picked over the
  // product's (taxRateBasisPoints is then that code's rate).
  vatCodeId?: string | null
  // A product line's own rate, to go back to when its code is cleared.
  productRateBasisPoints?: number
  // The line's category (a revenue account); null/undefined the sales account.
  ledgerAccountId?: string | null
}

export interface OrderDraft {
  warehouseId: string
  status: SalesOrderStatus
  // datetime-local value
  occurredAt: string
  number: string
  note: string
  customerId: string | null
  billing: Address
  shipping: Address
  shippingSameAsBilling: boolean
  lines: DraftLine[]
  shipping_cost: number
  feeLabel: string
  fee: number
  // The customer's own reference, such as their PO number.
  customerReference: string
  // The order's VAT mode; undefined follows the shop's.
  pricesIncludeTax?: boolean
  // The layout its confirmation prints in; null/undefined the default.
  layoutId?: string | null
}

/** A never-saved shop reads as all zero values, but its default is tax-inclusive prices. */
export function pricesIncludeTax(settings: { tenant_id: string; prices_include_tax: boolean } | null | undefined): boolean {
  if (!settings || !settings.tenant_id) return true
  return settings.prices_include_tax
}

const roundDiv = (a: number, b: number) => Math.floor((a * 2 + b) / (b * 2))

/** quantity x unit price and the VAT in it (inclusive) or on top of it (exclusive). */
export function priceLine(quantity: number, unitPrice: number, rateBasisPoints: number, inclusive: boolean): { total: number; tax: number } {
  const total = quantity * unitPrice
  if (rateBasisPoints <= 0 || total <= 0) return { total, tax: 0 }
  const tax = inclusive ? total - roundDiv(total * 10000, 10000 + rateBasisPoints) : roundDiv(total * rateBasisPoints, 10000)
  return { total, tax }
}

let keySeq = 0
const nextKey = () => `line-${++keySeq}`

/**
 * Adds a product at its sale price while one runs (or at unitPrice, the
 * same price in the order's VAT mode); the same product again raises its
 * quantity.
 */
export function addLine(lines: DraftLine[], row: PriceListRow, unitPrice?: number): DraftLine[] {
  if (lines.some(l => l.skuId === row.sku_id)) {
    return lines.map(l => (l.skuId === row.sku_id ? { ...l, quantity: l.quantity + 1 } : l))
  }
  const label = row.variant_name && row.variant_name !== row.product_name ? `${row.product_name} — ${row.variant_name}` : row.product_name
  return [...lines, {
    key: nextKey(), skuId: row.sku_id, label, skuCode: row.sku_code, quantity: 1,
    unitPrice: unitPrice ?? row.sale_price_minor_units ?? row.price_minor_units, taxRateBasisPoints: row.tax_rate_basis_points,
    productRateBasisPoints: row.tax_rate_basis_points,
    vatMissing: row.tax_rate_configured === false, available: row.available_quantity,
  }]
}

/** Adds an empty free line at the given VAT code (the most used, else the
 * shop's default) and category. */
export function addFreeLine(lines: DraftLine[], defaultCode: { id: string; rate_basis_points: number } | null, ledgerAccountId: string | null = null): DraftLine[] {
  return [...lines, {
    key: nextKey(), skuId: '', label: '', skuCode: '', quantity: 1, unitPrice: 0,
    taxRateBasisPoints: defaultCode?.rate_basis_points ?? 0, vatMissing: false, available: Number.POSITIVE_INFINITY,
    free: true, vatCodeId: defaultCode?.id ?? null, ...(ledgerAccountId && { ledgerAccountId }),
  }]
}

export interface RateSplit { rate_basis_points: number; net_minor: number; vat_minor: number }

export interface DraftTotals {
  lineTotals: number[]
  subtotal: number
  tax: number
  total: number
  // Excluding VAT, and VAT per rate (in the order rates first appear).
  net: number
  byRate: RateSplit[]
}

/** The shop's sales VAT codes, as far as pricing a line needs them. */
export type RateCode = { id: string; rate_basis_points: number }

/**
 * The rate a line is taxed at: its code's when the codes are known (a
 * line read back from a saved order only has the rate its amounts imply),
 * else the rate it carries.
 */
export function lineRate(l: DraftLine, codes: RateCode[] = []): number {
  const code = l.vatCodeId ? codes.find(c => c.id === l.vatCodeId) : undefined
  return code?.rate_basis_points ?? l.taxRateBasisPoints
}

export interface PricingContext {
  currency: string
  defaultRateBasisPoints: number
  pricesIncludeTax: boolean
  codes?: RateCode[]
}

/**
 * Splits a charge (shipping, a fee) over the goods' VAT rates in
 * proportion to their net amounts, the remainder to the largest share --
 * the server's split (domain/vat FollowGoods), by rate here. No goods with
 * a net amount: one share at fallbackRate.
 */
export function followGoods(goods: { rate: number; net: number }[], amount: number, fallbackRate: number): { rate: number; amount: number }[] {
  if (amount === 0) return []
  const nets = new Map<number, number>()
  for (const g of goods) nets.set(g.rate, (nets.get(g.rate) ?? 0) + g.net)
  const kept = [...nets].filter(([, net]) => net > 0)
  const total = kept.reduce((s, [, net]) => s + net, 0)
  if (total === 0) return [{ rate: fallbackRate, amount }]
  const sign = amount < 0 ? -1 : 1
  const abs = Math.abs(amount)
  const shares = kept.map(([rate, net]) => ({ rate, amount: Math.floor(abs * net / total) }))
  let largest = 0
  shares.forEach((sh, i) => { if (sh.amount > shares[largest].amount) largest = i })
  shares[largest].amount += abs - shares.reduce((s, sh) => s + sh.amount, 0)
  return shares.map(sh => ({ rate: sh.rate, amount: sh.amount * sign }))
}

/** Shipping and the fee follow the VAT of the goods (see followGoods). */
export function draftTotals(d: { lines: DraftLine[]; shipping: number; fee: number; defaultRateBasisPoints: number; pricesIncludeTax: boolean; codes?: RateCode[] }): DraftTotals {
  const lineRates = d.lines.map(l => lineRate(l, d.codes))
  const lines = d.lines.map((l, i) => priceLine(l.quantity, l.unitPrice, lineRates[i], d.pricesIncludeTax))
  const goods = lines.map((l, i) => ({ rate: lineRates[i], net: d.pricesIncludeTax ? l.total - l.tax : l.total }))
  const charges = [d.shipping, d.fee].flatMap(a => followGoods(goods, a, d.defaultRateBasisPoints))
  const priced = [
    ...lines.map((l, i) => ({ ...l, rate: lineRates[i] })),
    ...charges.map(c => {
      const p = priceLine(1, Math.abs(c.amount), c.rate, d.pricesIncludeTax)
      return c.amount < 0 ? { total: -p.total, tax: -p.tax, rate: c.rate } : { ...p, rate: c.rate }
    }),
  ]
  const subtotal = lines.reduce((s, l) => s + l.total, 0)
  const tax = priced.reduce((s, l) => s + l.tax, 0)
  const gross = subtotal + d.shipping + d.fee
  const total = d.pricesIncludeTax ? gross : gross + tax
  const byRate: RateSplit[] = []
  priced.forEach(l => {
    if (l.total === 0) return
    let r = byRate.find(x => x.rate_basis_points === l.rate)
    if (!r) byRate.push(r = { rate_basis_points: l.rate, net_minor: 0, vat_minor: 0 })
    r.net_minor += d.pricesIncludeTax ? l.total - l.tax : l.total
    r.vat_minor += l.tax
  })
  return { lineTotals: lines.map(l => l.total), subtotal, tax, total, net: total - tax, byRate }
}

export function toCreateInput(d: OrderDraft, ctx: PricingContext): CreateSalesOrderInput {
  const totals = draftTotals({ lines: d.lines, shipping: d.shipping_cost, fee: d.fee, ...ctx })
  const input: CreateSalesOrderInput = {
    warehouse_id: d.warehouseId, status: d.status, currency_code: ctx.currency,
    occurred_at: new Date(d.occurredAt).toISOString(), customer_note: d.note, customer_reference: d.customerReference.trim(),
    billing: d.billing, shipping: d.shippingSameAsBilling ? d.billing : d.shipping,
    shipping_total_minor_units: d.shipping_cost, total_minor_units: totals.total, tax_total_minor_units: totals.tax,
    line_items: d.lines.map(l => {
      const { total, tax } = priceLine(l.quantity, l.unitPrice, lineRate(l, ctx.codes), ctx.pricesIncludeTax)
      if (l.free) {
        return {
          free_line: true, vat_code_id: l.vatCodeId ?? null, name: l.label.trim(), quantity: l.quantity, price_minor_units: l.unitPrice,
          subtotal_minor_units: total, subtotal_tax_minor_units: tax, total_minor_units: total, total_tax_minor_units: tax,
          total_includes_tax: ctx.pricesIncludeTax, ...(l.ledgerAccountId && { ledger_account_id: l.ledgerAccountId }),
        }
      }
      return {
        sku_id: l.skuId, name: l.label, sku_code: l.skuCode, quantity: l.quantity, price_minor_units: l.unitPrice,
        subtotal_minor_units: total, subtotal_tax_minor_units: tax, total_minor_units: total, total_tax_minor_units: tax,
        total_includes_tax: ctx.pricesIncludeTax,
        ...(l.vatCodeId && { vat_code_id: l.vatCodeId }), ...(l.ledgerAccountId && { ledger_account_id: l.ledgerAccountId }),
      }
    }),
  }
  if (d.number.trim()) input.number = d.number.trim()
  if (d.customerId) input.customer_id = d.customerId
  if (d.layoutId) input.layout_id = d.layoutId
  if (d.fee > 0) {
    input.fee_label = d.feeLabel.trim()
    input.fee_total_minor_units = d.fee
  }
  return input
}
