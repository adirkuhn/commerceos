import { describe, expect, it } from 'vitest'
import { incomingTotals, selfAssessed } from '../totals'

describe('incomingTotals', () => {
  const local = { quantity_milli: 1000, unit_price_e4: 100000, vat_rate_basis_points: 2100, self_assessed: false }
  const eu = { ...local, self_assessed: true }

  it('keeps self-assessed VAT out of the amount to pay', () => {
    const t = incomingTotals([local, eu], false)
    expect(t).toMatchObject({ net_minor: 2000, vat_minor: 210, self_assessed_vat_minor: 210, gross_minor: 2210 })
    expect(t.by_rate).toHaveLength(2)
    expect(t.by_rate[1]).toMatchObject({ self_assessed: true, vat_minor: 210 })
  })

  it('takes a self-assessed price including VAT as the net, as the backend does', () => {
    const t = incomingTotals([local, eu], true)
    expect(t).toMatchObject({ net_minor: 826 + 1000, vat_minor: 174, self_assessed_vat_minor: 210, gross_minor: 2000 })
  })

  it('reads self-assessment from the boxes', () => {
    expect(selfAssessed(['4b', '5b'])).toBe(true)
    expect(selfAssessed(['5b'])).toBe(false)
    expect(selfAssessed(undefined)).toBe(false)
  })
})

describe('incomingTotals with an exact unit price', () => {
  it('adds 40.25 x 1.879 incl. 21% VAT up as the receipt does', () => {
    const t = incomingTotals([{ quantity_milli: 40250, unit_price_e4: 18790, vat_rate_basis_points: 2100, self_assessed: false }], true)
    expect(t).toMatchObject({ gross_minor: 7563, vat_minor: 1313, net_minor: 6250 })
  })
})
