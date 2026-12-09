import { describe, expect, it } from 'vitest'
import { formatMonthName } from '../date'

describe('formatMonthName', () => {
  it('names a month in the language asked', () => {
    expect(formatMonthName(1, 'en')).toBe('January')
    expect(formatMonthName(7, 'nl')).toBe('juli')
    expect(formatMonthName(12, 'pt-BR')).toBe('dezembro')
  })
})
