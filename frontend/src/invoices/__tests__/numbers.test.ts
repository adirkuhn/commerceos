import { describe, expect, it } from 'vitest'
import { formatQuantity, lineAmount, parseMinor, parseQuantity, totals } from '../numbers'

describe('parseQuantity', () => {
  it('reads whole and decimal quantities into thousandths', () => {
    expect(parseQuantity('2')).toBe(2000)
    expect(parseQuantity('1.5')).toBe(1500)
    expect(parseQuantity('1,5')).toBe(1500)
    expect(parseQuantity(' 0,125 ')).toBe(125)
    expect(parseQuantity('-1')).toBe(-1000)
  })
  it('refuses what is not a quantity', () => {
    expect(parseQuantity('')).toBeNull()
    expect(parseQuantity('abc')).toBeNull()
    expect(parseQuantity('1.2345')).toBeNull()
  })
})

describe('formatQuantity', () => {
  it('drops trailing zeros', () => {
    expect(formatQuantity(2000, 'en')).toBe('2')
    expect(formatQuantity(1500, 'en')).toBe('1.5')
    expect(formatQuantity(1500, 'nl')).toBe('1,5')
    expect(formatQuantity(125, 'en')).toBe('0.125')
  })
})

describe('parseMinor', () => {
  it('reads amounts into cents', () => {
    expect(parseMinor('12.50')).toBe(1250)
    expect(parseMinor('12,5')).toBe(1250)
    expect(parseMinor('1250')).toBe(125000)
    expect(parseMinor('-3')).toBe(-300)
    expect(parseMinor('1.234')).toBeNull()
    expect(parseMinor('')).toBeNull()
  })
})

describe('lineAmount and totals', () => {
  it('rounds a line half away from zero', () => {
    expect(lineAmount(333, 1250)).toBe(416)
    expect(lineAmount(-333, 1250)).toBe(-416)
  })

  it('rounds VAT once per rate, excluding VAT', () => {
    const t = totals([
      { quantity_milli: 1000, unit_price_minor: 1000, vat_rate_basis_points: 2100 },
      { quantity_milli: 3000, unit_price_minor: 333, vat_rate_basis_points: 2100 },
      { quantity_milli: 1000, unit_price_minor: 500, vat_rate_basis_points: 900 },
    ], false)
    expect(t).toEqual({
      net_minor: 2499, vat_minor: 465, gross_minor: 2964,
      by_rate: [{ rate_basis_points: 2100, net_minor: 1999, vat_minor: 420 }, { rate_basis_points: 900, net_minor: 500, vat_minor: 45 }],
    })
  })

  it('takes the VAT out of prices that include it', () => {
    const t = totals([{ quantity_milli: 1000, unit_price_minor: 1210, vat_rate_basis_points: 2100 }], true)
    expect(t.by_rate).toEqual([{ rate_basis_points: 2100, net_minor: 1000, vat_minor: 210 }])
    expect(t.gross_minor).toBe(1210)
  })
})

describe('credit notes', () => {
  it('never gives a negative zero, which would show as -€0.00', () => {
    const t = totals([{ quantity_milli: -2000, unit_price_minor: 1250, vat_rate_basis_points: 0 }], false)
    expect(Object.is(t.vat_minor, -0)).toBe(false)
    expect(Object.is(t.by_rate[0].vat_minor, -0)).toBe(false)
    expect(t.gross_minor).toBe(-2500)
  })
})

describe('totals with lines copied from an order', () => {
  it('adds copied lines as charged and works out the typed ones per rate', () => {
    const copied = (net: number, vat: number) => ({ quantity_milli: 1000, unit_price_minor: net, vat_rate_basis_points: 900, net_minor: net, vat_minor: vat })
    const got = totals([copied(1008, 91), copied(913, 82), copied(450, 40), { quantity_milli: 1000, unit_price_minor: 333, vat_rate_basis_points: 900 }], false)
    // Typed 3.33 at 9%: 0.30; the copied lines' VAT as charged.
    expect(got.by_rate).toEqual([{ rate_basis_points: 900, net_minor: 1008 + 913 + 450 + 333, vat_minor: 91 + 82 + 40 + 30 }])
    expect(got.gross_minor).toBe(2704 + 243)
    expect(totals([copied(1008, 91)], true).gross_minor).toBe(1099)
  })
})
