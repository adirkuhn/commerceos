import { describe, expect, it } from 'vitest'
import { draftFrom, parsePercent, percentText, sharesOf, sumPercent } from '../splitForm'
import type { ProfitSplit } from '../types'

const split = (over: Partial<ProfitSplit> = {}): ProfitSplit => ({
  year_id: 'y', start_date: '2025-01-01', end_date: '2025-12-31', closed: false, legal_form: 'vof', set: false, problem: null,
  result_minor: 0, partners: [{ partner_id: 'a', name: 'Anna', capital_at_start_minor: 0 }, { partner_id: 'b', name: 'Bo', capital_at_start_minor: 0 },
    { partner_id: 'c', name: 'Cas', capital_at_start_minor: 0 }],
  shares: [], allocations: [], ...over,
})

describe('percentages', () => {
  it('reads and writes basis points', () => {
    expect(parsePercent('50')).toBe(5000)
    expect(parsePercent('33,33')).toBe(3333)
    expect(parsePercent(' 12.5 ')).toBe(1250)
    expect(parsePercent('')).toBe(0)
    expect(parsePercent('abc')).toBeNull()
    expect(parsePercent('-1')).toBeNull()
    expect(parsePercent('1.234')).toBeNull()
    expect(percentText(3333)).toBe('33.33')
    expect(percentText(5000)).toBe('50')
  })
})

describe('the split form', () => {
  it('starts from the shares set', () => {
    const d = draftFrom(split({ set: true, shares: [{ partner_id: 'a', labour_fee_minor: 150000, interest_basis_points: 500, share_basis_points: 10000 }] }))
    expect(d[0]).toEqual({ partnerId: 'a', name: 'Anna', fee: '1500.00', interest: '5', share: '100' })
    expect(d[1]).toEqual({ partnerId: 'b', name: 'Bo', fee: '', interest: '', share: '' })
  })

  it('starts unset with equal shares, the cent left to the first', () => {
    const d = draftFrom(split())
    expect(d.map(r => r.share)).toEqual(['33.34', '33.33', '33.33'])
    expect(sumPercent(d)).toBe(10000)
  })

  it('turns the form into shares, or null when a field is not a number', () => {
    const d = draftFrom(split())
    d[0].fee = '1000,50'
    expect(sharesOf(d)?.[0]).toEqual({ partner_id: 'a', labour_fee_minor: 100050, interest_basis_points: 0, share_basis_points: 3334 })
    d[1].interest = 'x'
    expect(sharesOf(d)).toBeNull()
  })
})
