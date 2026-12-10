import { describe, it, expect } from 'vitest'
import { monthOf, nextMonthOf, previousMonthOf } from '../period'

describe('monthOf', () => {
  it('is the first and last day of the month', () => {
    expect(monthOf('2026-12-09')).toEqual({ from: '2026-12-01', to: '2026-12-31' })
    expect(monthOf('2028-02-10')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
    expect(monthOf('2026-04-30')).toEqual({ from: '2026-04-01', to: '2026-04-30' })
  })
})

describe('previousMonthOf', () => {
  it('is the whole month before the one around day', () => {
    expect(previousMonthOf('2026-12-09')).toEqual({ from: '2026-11-01', to: '2026-11-30' })
    expect(previousMonthOf('2027-01-15')).toEqual({ from: '2026-12-01', to: '2026-12-31' })
    expect(previousMonthOf('2028-03-31')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  })
})

describe('nextMonthOf', () => {
  it('is the whole month after the one around day', () => {
    expect(nextMonthOf('2026-11-30')).toEqual({ from: '2026-12-01', to: '2026-12-31' })
    expect(nextMonthOf('2026-12-01')).toEqual({ from: '2027-01-01', to: '2027-01-31' })
  })
})
