import { describe, it, expect } from 'vitest'
import { formatMoney } from '../money'

describe('formatMoney', () => {
  it('formats minor units as a localized currency amount', () => {
    expect(formatMoney(13000, 'EUR')).toBe(new Intl.NumberFormat(undefined, { style: 'currency', currency: 'EUR' }).format(130))
  })

  it('uses the fallback currency when none is given (USD by default)', () => {
    expect(formatMoney(100, '')).toBe(new Intl.NumberFormat(undefined, { style: 'currency', currency: 'USD' }).format(1))
    expect(formatMoney(100, '', 'EUR')).toBe(new Intl.NumberFormat(undefined, { style: 'currency', currency: 'EUR' }).format(1))
  })

  it('formats in a given locale, e.g. the language the screen is in', () => {
    expect(formatMoney(999, 'EUR', 'USD', 'pt-BR')).toBe(new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'EUR' }).format(9.99))
    expect(formatMoney(999, 'EUR', 'USD', 'pt-BR')).toContain('9,99')
  })

  it('falls back to plain "<amount> <code>" for a code Intl rejects', () => {
    expect(formatMoney(1250, 'NOT-A-CODE')).toBe('12.50 NOT-A-CODE')
  })
})
