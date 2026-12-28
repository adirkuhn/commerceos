import { describe, expect, it } from 'vitest'
import { defaultYear, wholeEuros } from '../taxValues'
import type { FinancialYear } from '../../journal/types'

const year = (id: string, start: string, status: 'open' | 'closed'): FinancialYear =>
  ({ id, start_date: start, end_date: start.replace('-01-01', '-12-31'), status, closable: false, reopenable: false })

describe('whole euros', () => {
  it('rounds half away from zero', () => {
    expect(wholeEuros(6050049)).toBe('60500')
    expect(wholeEuros(6050050)).toBe('60501')
    expect(wholeEuros(-150)).toBe('-2')
    expect(wholeEuros(-49)).toBe('0')
    expect(wholeEuros(0)).toBe('0')
  })
})

describe('the year to open', () => {
  const years = [year('y24', '2024-01-01', 'closed'), year('y26', '2026-01-01', 'open'), year('y25', '2025-01-01', 'closed')]
  it('is the one asked, else the latest closed, else the latest', () => {
    expect(defaultYear(years, 'y26')?.id).toBe('y26')
    expect(defaultYear(years, 'gone')?.id).toBe('y25')
    expect(defaultYear(years, null)?.id).toBe('y25')
    expect(defaultYear([year('y26', '2026-01-01', 'open')], null)?.id).toBe('y26')
    expect(defaultYear([], null)).toBeUndefined()
  })
})
