import type { Rate, StatementLine, Totals } from './courierTypes'

// Statement helpers: what the shop owes a courier for the deliveries it
// picks, the same sums the backend makes when it pays them.

const roundDiv = (a: number, b: number) => Math.floor((a * 2 + b) / (b * 2))

// Adds up amounts (excluding VAT) and puts VAT on the sum, rounded half up.
export function totalsFor(amounts: number[], vatRateBasisPoints: number): Totals {
  const subtotal = amounts.reduce((sum, a) => sum + a, 0)
  const vat = roundDiv(subtotal * vatRateBasisPoints, 10_000)
  return { subtotal_minor: subtotal, vat_minor: vat, total_minor: subtotal + vat }
}

// Lines that can be paid now: unpaid, with their km when paid per km.
export function payableIds(lines: StatementLine[]): string[] {
  return lines.filter(l => !l.payout_id && !l.needs_km).map(l => l.sales_order_id)
}

export function selectedTotals(lines: StatementLine[], selected: ReadonlySet<string>, vatRateBasisPoints: number): Totals {
  return totalsFor(lines.filter(l => selected.has(l.sales_order_id)).map(l => l.amount_minor), vatRateBasisPoints)
}

// "12.5" -> 12.5; "" -> null (clear); anything else (negative, text) -> undefined.
export function parseKm(text: string): number | null | undefined {
  const trimmed = text.trim().replace(',', '.')
  if (trimmed === '') return null
  const n = Number(trimmed)
  return Number.isFinite(n) && n >= 0 ? n : undefined
}

// A rate as the courier reads it: "€3.00 + €0.40/km". formatMoney is the
// app's money formatter.
export function rateText(rate: Rate, formatMoney: (minor: number) => string, perKm: string): string {
  const parts: string[] = []
  if (rate.fixed_minor > 0 || rate.per_km_minor === 0) parts.push(formatMoney(rate.fixed_minor))
  if (rate.per_km_minor > 0) parts.push(`${formatMoney(rate.per_km_minor)}/${perKm}`)
  return parts.join(' + ')
}

export interface StatementCsvLabels {
  header: string[]
  paid: string
  unpaid: string
  needsKm: string
}

// The statement as CSV: one row per delivery, money as plain decimals so a
// spreadsheet adds them up.
export function statementCsv(lines: StatementLine[], labels: StatementCsvLabels): string {
  const decimal = (minor: number) => (minor / 100).toFixed(2)
  const rows = lines.map(l => [
    l.delivery_date, l.order_number, l.recipient_name, l.recipient_city, l.shipping_method_title || l.shipping_method,
    l.distance_km != null ? String(l.distance_km) : '', decimal(l.rate.fixed_minor), decimal(l.rate.per_km_minor), decimal(l.amount_minor),
    l.payout_id ? labels.paid : l.needs_km ? labels.needsKm : labels.unpaid,
  ])
  return [labels.header, ...rows].map(row => row.map(cell => `"${cell.replace(/"/g, '""')}"`).join(',')).join('\n')
}
