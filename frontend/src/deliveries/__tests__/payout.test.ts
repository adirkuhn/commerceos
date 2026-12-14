import { describe, it, expect } from 'vitest'
import { payoutCsv, payoutsPage } from '../payout'
import type { PayoutLine } from '../courierTypes'

function line(overrides: Partial<PayoutLine> = {}): PayoutLine {
  return {
    sales_order_id: 'so-1', order_number: '1001', delivery_date: '2026-12-12', shipping_method: 'own_van', shipping_method_title: 'Own van',
    recipient_name: 'Jane "J" Doe', recipient_city: 'Utrecht', customer_id: null, distance_km: 12.5,
    rate: { fixed_minor: 300, per_km_minor: 40 }, amount_minor: 800, ...overrides,
  }
}

describe('payoutCsv', () => {
  it('writes one quoted row per shipment with plain decimals', () => {
    const csv = payoutCsv([line(), line({ order_number: '1002', distance_km: null, shipping_method_title: '', amount_minor: 300 })], ['Day', 'Order'])
    expect(csv.split('\n')).toEqual([
      '"Day","Order"',
      '"2026-12-12","1001","Jane ""J"" Doe","Utrecht","Own van","12.5","3.00","0.40","8.00"',
      '"2026-12-12","1002","Jane ""J"" Doe","Utrecht","own_van","","3.00","0.40","3.00"',
    ])
  })
})

describe('payoutsPage', () => {
  it('reads a 1-based page from the URL, falling back to 1', () => {
    expect(payoutsPage('3')).toBe(3)
    expect(payoutsPage('')).toBe(1)
    expect(payoutsPage('0')).toBe(1)
    expect(payoutsPage('x')).toBe(1)
  })
})
