import type { Totals } from './types'

// Quantities are thousandths (1500 is 1.5), amounts minor units; both are
// typed with a dot or a comma.

const QUANTITY = /^-?\d+([.,]\d{1,3})?$/
const AMOUNT = /^-?\d+([.,]\d{1,2})?$/

function scaled(text: string, pattern: RegExp, scale: number): number | null {
  const s = text.trim()
  if (!pattern.test(s)) return null
  const negative = s.startsWith('-')
  const [whole, frac = ''] = s.replace('-', '').split(/[.,]/)
  const digits = String(scale).length - 1
  const value = Number(whole) * scale + Number(frac.padEnd(digits, '0'))
  return negative ? -value : value
}

export function parseQuantity(text: string): number | null {
  return scaled(text, QUANTITY, 1000)
}

export function parseMinor(text: string): number | null {
  return scaled(text, AMOUNT, 100)
}

export function formatQuantity(milli: number, language: string): string {
  return new Intl.NumberFormat(language, { maximumFractionDigits: 3, useGrouping: false }).format(milli / 1000)
}

// Half away from zero, as the backend rounds.
function roundDiv(n: number, d: number): number {
  // "|| 0" turns -0 into 0, which would print as -€0.00.
  return Math.sign(n) * Math.round(Math.abs(n) / d) || 0
}

export function lineAmount(quantityMilli: number, unitPriceMinor: number): number {
  return roundDiv(quantityMilli * unitPriceMinor, 1000)
}

// A line for the totals; net_minor and vat_minor (both) are a line copied
// from an order, counted as charged.
interface TotalsLine { quantity_milli: number; unit_price_minor: number; vat_rate_basis_points: number; net_minor?: number | null; vat_minor?: number | null }

// The invoice's totals as the backend works them out: lines added up per
// rate (in the order rates appear), VAT rounded once per rate -- a line
// copied from an order adds its own net and VAT as they are.
export function totals(lines: TotalsLine[], pricesIncludeTax: boolean): Totals {
  const sums = new Map<number, number>()
  const copied = new Map<number, { net: number; vat: number }>()
  for (const l of lines) {
    const rate = l.vat_rate_basis_points
    if (!sums.has(rate)) sums.set(rate, 0)
    if (l.net_minor != null && l.vat_minor != null) {
      const c = copied.get(rate) ?? { net: 0, vat: 0 }
      copied.set(rate, { net: c.net + l.net_minor, vat: c.vat + l.vat_minor })
      continue
    }
    sums.set(rate, (sums.get(rate) ?? 0) + lineAmount(l.quantity_milli, l.unit_price_minor))
  }
  const out: Totals = { net_minor: 0, vat_minor: 0, gross_minor: 0, by_rate: [] }
  for (const [rate, sum] of sums) {
    const c = copied.get(rate) ?? { net: 0, vat: 0 }
    const vat = (pricesIncludeTax ? roundDiv(sum * rate, 10000 + rate) : roundDiv(sum * rate, 10000)) + c.vat
    const net = (pricesIncludeTax ? sum - (vat - c.vat) : sum) + c.net
    out.by_rate.push({ rate_basis_points: rate, net_minor: net, vat_minor: vat })
    out.net_minor += net
    out.vat_minor += vat
  }
  out.gross_minor = out.net_minor + out.vat_minor
  return out
}
