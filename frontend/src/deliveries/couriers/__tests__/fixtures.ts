import type { Payout, PayoutLine } from '../../courierTypes'

export function payoutLine(overrides: Partial<PayoutLine> = {}): PayoutLine {
  return {
    sales_order_id: 'so-1', order_number: '1001', delivery_date: '2026-12-12', shipping_method: 'own_van', shipping_method_title: 'Own van',
    recipient_name: 'Ana Silva', recipient_city: 'Utrecht', customer_id: 'cu-1', distance_km: 12.5,
    rate: { fixed_minor: 300, per_km_minor: 40 }, amount_minor: 800, ...overrides,
  }
}

export function payout(overrides: Partial<Payout> = {}): Payout {
  return {
    id: 'p-1', courier_id: 'c-1', courier_name: 'Jan', currency_code: 'EUR', period_from: '2026-12-01', period_to: '2026-12-31',
    vat_rate_basis_points: 2100, totals: { subtotal_minor: 1100, vat_minor: 231, total_minor: 1331 }, invoice_reference: '', note: '',
    status: 'open', created_at: '2026-12-14T10:00:00Z', paid_at: null, paid_on: null, voided_at: null, deliveries: 2,
    lines: [payoutLine(), payoutLine({ sales_order_id: 'so-2', order_number: '1002', recipient_name: 'Guest', customer_id: null, amount_minor: 300 })],
    files: [], ...overrides,
  }
}
