import type { PayoutLine } from './courierTypes'

// Payout helpers: the payment's shipments as CSV, and its list page.

// The payment's shipments as CSV (header given translated), money as plain
// decimals so a spreadsheet adds them up.
export function payoutCsv(lines: PayoutLine[], header: string[]): string {
  const decimal = (minor: number) => (minor / 100).toFixed(2)
  const rows = lines.map(l => [
    l.delivery_date, l.order_number, l.recipient_name, l.recipient_city, l.shipping_method_title || l.shipping_method,
    l.distance_km != null ? String(l.distance_km) : '', decimal(l.rate.fixed_minor), decimal(l.rate.per_km_minor), decimal(l.amount_minor),
  ])
  return [header, ...rows].map(row => row.map(cell => `"${cell.replace(/"/g, '""')}"`).join(',')).join('\n')
}

export const PAYOUTS_PER_PAGE = 10

// The payments page from ?payments=, 1 when missing or not a page.
export function payoutsPage(param: string): number {
  const n = Number(param)
  return Number.isInteger(n) && n >= 1 ? n : 1
}
