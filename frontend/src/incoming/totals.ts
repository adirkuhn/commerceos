import { lineAmountE4 } from './unitPrice'

// Boxes whose VAT the shop charges itself on a purchase (reverse charge,
// EU purchases, imports): reported, never paid to the supplier.
const SELF_ASSESSED_BOXES = new Set(['2a', '4a', '4b'])

export function selfAssessed(boxes: string[] | undefined): boolean {
  return (boxes ?? []).some(b => SELF_ASSESSED_BOXES.has(b))
}

export interface IncomingTotalsLine {
  quantity_milli: number
  /** The exact unit price in ten-thousandths (see unitPrice). */
  unit_price_e4: number
  vat_rate_basis_points: number
  self_assessed: boolean
}

export interface IncomingRateTotal {
  rate_basis_points: number
  net_minor: number
  vat_minor: number
  self_assessed?: boolean
}

export interface IncomingTotals {
  net_minor: number
  vat_minor: number
  self_assessed_vat_minor?: number
  gross_minor: number
  by_rate: IncomingRateTotal[]
}

// Half away from zero, as the backend rounds.
function roundDiv(n: number, d: number): number {
  return Math.sign(n) * Math.round(Math.abs(n) / d) || 0
}

// A document's totals as the backend works them out: lines added up per
// rate and self-assessment, VAT rounded once per group. Self-assessed VAT
// is not part of the gross: the supplier charged none.
export function incomingTotals(lines: IncomingTotalsLine[], pricesIncludeTax: boolean): IncomingTotals {
  const sums = new Map<string, { rate: number; self: boolean; sum: number }>()
  for (const l of lines) {
    const key = `${l.vat_rate_basis_points}:${l.self_assessed}`
    const g = sums.get(key) ?? { rate: l.vat_rate_basis_points, self: l.self_assessed, sum: 0 }
    g.sum += lineAmountE4(l.quantity_milli, l.unit_price_e4)
    sums.set(key, g)
  }
  const out: IncomingTotals = { net_minor: 0, vat_minor: 0, self_assessed_vat_minor: 0, gross_minor: 0, by_rate: [] }
  for (const { rate, self, sum } of sums.values()) {
    const incl = pricesIncludeTax && !self
    const vat = incl ? roundDiv(sum * rate, 10000 + rate) : roundDiv(sum * rate, 10000)
    const net = incl ? sum - vat : sum
    out.by_rate.push({ rate_basis_points: rate, net_minor: net, vat_minor: vat, self_assessed: self })
    out.net_minor += net
    if (self) out.self_assessed_vat_minor! += vat
    else out.vat_minor += vat
  }
  out.gross_minor = out.net_minor + out.vat_minor
  return out
}
