import { describe, expect, it } from 'vitest'
import { parseMinor } from '../../invoices/numbers'
import { centsOf, formatUnitPrice, lineAmountE4, parseUnitPrice, unitPriceE4Of, unitPriceFields } from '../unitPrice'

describe('parseUnitPrice', () => {
  it('reads up to 4 decimals, with a dot or a comma, in ten-thousandths', () => {
    expect(parseUnitPrice('1.879')).toBe(18790)
    expect(parseUnitPrice('1,879')).toBe(18790)
    expect(parseUnitPrice('1.88')).toBe(18800)
    expect(parseUnitPrice('10')).toBe(100000)
    expect(parseUnitPrice('0,1234')).toBe(1234)
    expect(parseUnitPrice('-1.879')).toBe(-18790)
    expect(parseUnitPrice(' 2.5 ')).toBe(25000)
  })

  it('refuses more than 4 decimals and what is no number', () => {
    expect(parseUnitPrice('1.87999')).toBeNull()
    expect(parseUnitPrice('')).toBeNull()
    expect(parseUnitPrice('abc')).toBeNull()
    expect(parseUnitPrice('1.')).toBeNull()
  })

  it('leaves amounts at 2 decimals', () => {
    expect(parseMinor('1.879')).toBeNull()
  })
})

describe('formatUnitPrice', () => {
  it('shows the price as typed: whole cents keep 2 decimals', () => {
    expect(formatUnitPrice(18790)).toBe('1.879')
    expect(formatUnitPrice(18800)).toBe('1.88')
    expect(formatUnitPrice(100000)).toBe('10.00')
    expect(formatUnitPrice(1234)).toBe('0.1234')
    expect(formatUnitPrice(-18790)).toBe('-1.879')
    expect(formatUnitPrice(-500)).toBe('-0.05')
  })
})

describe('the exact price and its cents', () => {
  it('rounds to the cent half away from zero, as the backend', () => {
    expect(centsOf(18790)).toBe(188)
    expect(centsOf(18750)).toBe(188)
    expect(centsOf(-18750)).toBe(-188)
    expect(centsOf(18749)).toBe(187)
  })

  it('is quantity x exact price, rounded once', () => {
    expect(lineAmountE4(40250, 18790)).toBe(7563)
    expect(lineAmountE4(40250, -18790)).toBe(-7563)
    expect(lineAmountE4(40250, 18800)).toBe(7567)
    expect(lineAmountE4(0, 18800)).toBe(0)
  })

  it('reads a line from the API, also one without unit_price', () => {
    expect(unitPriceE4Of({ unit_price_minor: 188, unit_price: '1.879' })).toBe(18790)
    expect(unitPriceE4Of({ unit_price_minor: 188 })).toBe(18800)
  })

  it('sends both the exact price and its cents', () => {
    expect(unitPriceFields(18790)).toEqual({ unit_price_minor: 188, unit_price: '1.879' })
  })
})
