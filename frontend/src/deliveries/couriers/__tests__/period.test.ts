import { describe, it, expect } from 'vitest'
import { monthOf } from '../period'

describe('monthOf', () => {
  it('is the first and last day of the month', () => {
    expect(monthOf('2026-12-09')).toEqual({ from: '2026-12-01', to: '2026-12-31' })
    expect(monthOf('2028-02-10')).toEqual({ from: '2028-02-01', to: '2028-02-29' })
    expect(monthOf('2026-04-30')).toEqual({ from: '2026-04-01', to: '2026-04-30' })
  })
})
