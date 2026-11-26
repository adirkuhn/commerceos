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

interface TotalsLine { quantity_milli: number; unit_price_minor: number; vat_rate_basis_points: number }

// The invoice's totals as the backend works them out: lines added up per
// rate (in the order rates appear), VAT rounded once per rate.
export function totals(lines: TotalsLine[], pricesIncludeTax: boolean): Totals {
  const sums = new Map<number, number>()
  for (const l of lines) {
    sums.set(l.vat_rate_basis_points, (sums.get(l.vat_rate_basis_points) ?? 0) + lineAmount(l.quantity_milli, l.unit_price_minor))
  }
  const out: Totals = { net_minor: 0, vat_minor: 0, gross_minor: 0, by_rate: [] }
  for (const [rate, sum] of sums) {
    const vat = pricesIncludeTax ? roundDiv(sum * rate, 10000 + rate) : roundDiv(sum * rate, 10000)
    const net = pricesIncludeTax ? sum - vat : sum
    out.by_rate.push({ rate_basis_points: rate, net_minor: net, vat_minor: vat })
    out.net_minor += net
    out.vat_minor += vat
  }
  out.gross_minor = out.net_minor + out.vat_minor
  return out
}
