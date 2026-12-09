import { describe, it, expect } from 'vitest'
import { parseKm, payableIds, rateText, selectedTotals, statementCsv, totalsFor } from '../statement'
import type { StatementLine } from '../courierTypes'

function line(overrides: Partial<StatementLine> = {}): StatementLine {
  return {
    sales_order_id: 'so-1', order_number: '1001', delivery_date: '2026-12-12', shipping_method: 'own_van', shipping_method_title: 'Own van',
    recipient_name: 'Jane', recipient_city: 'Utrecht', distance_km: 12.5, rate: { fixed_minor: 300, per_km_minor: 40 },
    amount_minor: 800, needs_km: false, payout_id: null, ...overrides,
  }
}

describe('totalsFor', () => {
  it('puts VAT on the sum, rounded half up, like the backend', () => {
    expect(totalsFor([100, 150], 2100)).toEqual({ subtotal_minor: 250, vat_minor: 53, total_minor: 303 })
    expect(totalsFor([], 2100)).toEqual({ subtotal_minor: 0, vat_minor: 0, total_minor: 0 })
  })
})

describe('payableIds / selectedTotals', () => {
  const lines = [line(), line({ sales_order_id: 'so-2', payout_id: 'p-1' }), line({ sales_order_id: 'so-3', needs_km: true, amount_minor: 300 })]

  it('offers only unpaid deliveries with their km', () => {
    expect(payableIds(lines)).toEqual(['so-1'])
  })

  it('totals the chosen ones', () => {
    expect(selectedTotals(lines, new Set(['so-1']), 2100)).toEqual({ subtotal_minor: 800, vat_minor: 168, total_minor: 968 })
  })
})

describe('parseKm', () => {
  it('reads km, a comma too', () => {
    expect(parseKm('12.5')).toBe(12.5)
    expect(parseKm(' 7,25 ')).toBe(7.25)
    expect(parseKm('0')).toBe(0)
  })

  it('is null for blank and undefined for nonsense', () => {
    expect(parseKm('')).toBeNull()
    expect(parseKm('-1')).toBeUndefined()
    expect(parseKm('far')).toBeUndefined()
  })
})

describe('rateText', () => {
  const money = (m: number) => `€${(m / 100).toFixed(2)}`
  it('names the fixed and per-km parts', () => {
    expect(rateText({ fixed_minor: 300, per_km_minor: 40 }, money, 'km')).toBe('€3.00 + €0.40/km')
    expect(rateText({ fixed_minor: 0, per_km_minor: 40 }, money, 'km')).toBe('€0.40/km')
    expect(rateText({ fixed_minor: 500, per_km_minor: 0 }, money, 'km')).toBe('€5.00')
    expect(rateText({ fixed_minor: 0, per_km_minor: 0 }, money, 'km')).toBe('€0.00')
  })
})

describe('statementCsv', () => {
  it('writes a header and one quoted row per delivery', () => {
    const csv = statementCsv([line({ recipient_name: 'Jan "Snel"' }), line({ sales_order_id: 'so-2', payout_id: 'p-1', distance_km: null })],
      { header: ['Day', 'Order'], paid: 'Paid', unpaid: 'Unpaid', needsKm: 'Km missing' })
    const rows = csv.split('\n')
    expect(rows[0]).toBe('"Day","Order"')
    expect(rows[1]).toBe('"2026-12-12","1001","Jan ""Snel""","Utrecht","Own van","12.5","3.00","0.40","8.00","Unpaid"')
    expect(rows[2]).toContain('"","3.00","0.40","8.00","Paid"')
  })
})
