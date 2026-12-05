import { describe, it, expect } from 'vitest'
import { formatRate, parseRate } from '../rate'

describe('parseRate', () => {
  it('reads a decimal rate as millionths, without floating point', () => {
    expect(parseRate('1.0876')).toBe(1_087_600)
    expect(parseRate('162.53')).toBe(162_530_000)
    expect(parseRate('0.000001')).toBe(1)
    expect(parseRate(' 4,5 ')).toBe(4_500_000)
    expect(parseRate('1')).toBe(1_000_000)
  })

  it('refuses what is not a positive rate with at most 6 decimals', () => {
    for (const bad of ['', '0', '0.0000001', '-1', 'abc', '1.2.3', '.5', '1.', '12345678']) {
      expect(parseRate(bad)).toBeNull()
    }
  })
})

describe('formatRate', () => {
  it('writes millionths without trailing zeros', () => {
    expect(formatRate(1_087_600)).toBe('1.0876')
    expect(formatRate(162_530_000)).toBe('162.53')
    expect(formatRate(1_000_000)).toBe('1')
    expect(formatRate(1)).toBe('0.000001')
  })
})
