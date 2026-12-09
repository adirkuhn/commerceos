import { describe, expect, it } from 'vitest'
import {
  asOf, balanceColumns, carryPeriod, comparePeriod, DEFAULT_STATE, formatPeriod, monthsOf, parsePeriod, parseState, perMonthAllowed,
  profitColumns, stepPeriod, switchKind, type PeriodState, type ReportPeriod,
} from '../reportPeriod'

const TODAY = '2026-11-20'
const q4: ReportPeriod = { kind: 'quarter', from: '2026-10-01', to: '2026-12-31' }
const state = (period: ReportPeriod, perMonth = false, compare: PeriodState['compare'] = 'none'): PeriodState => ({ period, perMonth, compare })

describe('parsePeriod and formatPeriod', () => {
  it('reads months, quarters, years and custom ranges and writes them back', () => {
    expect(parsePeriod('2026-11', TODAY)).toEqual({ kind: 'month', from: '2026-11-01', to: '2026-11-30' })
    expect(parsePeriod('2024-02', TODAY)).toEqual({ kind: 'month', from: '2024-02-01', to: '2024-02-29' })
    expect(parsePeriod('2026-Q4', TODAY)).toEqual(q4)
    expect(parsePeriod('2025', TODAY)).toEqual({ kind: 'year', from: '2025-01-01', to: '2025-12-31' })
    expect(parsePeriod('2026-01-15..2026-03-10', TODAY)).toEqual({ kind: 'custom', from: '2026-01-15', to: '2026-03-10' })
    for (const raw of ['2026-11', '2026-Q4', '2025', '2026-01-15..2026-03-10']) expect(formatPeriod(parsePeriod(raw, TODAY))).toBe(raw)
  })

  it('falls back to the current quarter for nothing or nonsense', () => {
    expect(parsePeriod(null, TODAY)).toEqual(q4)
    for (const bad of ['2026-13', '2026-Q5', 'soon', '2026-03-10..2026-01-15', '2026-02-30..2026-03-01']) expect(parsePeriod(bad, TODAY)).toEqual(q4)
  })
})

describe('stepPeriod', () => {
  it('moves a month, quarter or year at a time, across years', () => {
    expect(stepPeriod({ kind: 'month', from: '2026-01-01', to: '2026-01-31' }, -1)).toEqual({ kind: 'month', from: '2025-12-01', to: '2025-12-31' })
    expect(stepPeriod(q4, 1)).toEqual({ kind: 'quarter', from: '2027-01-01', to: '2027-03-31' })
    expect(stepPeriod({ kind: 'year', from: '2026-01-01', to: '2026-12-31' }, -1)).toEqual({ kind: 'year', from: '2025-01-01', to: '2025-12-31' })
  })

  it('moves a custom range by its own length', () => {
    expect(stepPeriod({ kind: 'custom', from: '2026-01-11', to: '2026-01-20' }, 1)).toEqual({ kind: 'custom', from: '2026-01-21', to: '2026-01-30' })
  })
})

describe('switchKind', () => {
  it('lands on the period holding today while today is inside, else the end', () => {
    expect(switchKind(q4, 'month', TODAY)).toEqual({ kind: 'month', from: '2026-11-01', to: '2026-11-30' })
    expect(switchKind({ kind: 'quarter', from: '2025-04-01', to: '2025-06-30' }, 'month', TODAY)).toEqual({ kind: 'month', from: '2025-06-01', to: '2025-06-30' })
    expect(switchKind(q4, 'year', TODAY)).toEqual({ kind: 'year', from: '2026-01-01', to: '2026-12-31' })
    expect(switchKind(q4, 'custom', TODAY)).toEqual({ kind: 'custom', from: '2026-10-01', to: '2026-12-31' })
  })
})

describe('comparePeriod', () => {
  it('is the period before, or the same one a year earlier', () => {
    expect(comparePeriod(q4, 'previous')).toEqual({ kind: 'quarter', from: '2026-07-01', to: '2026-09-30' })
    expect(comparePeriod(q4, 'lastYear')).toEqual({ kind: 'quarter', from: '2025-10-01', to: '2025-12-31' })
    expect(comparePeriod({ kind: 'month', from: '2024-02-01', to: '2024-02-29' }, 'lastYear')).toEqual({ kind: 'month', from: '2023-02-01', to: '2023-02-28' })
    expect(comparePeriod({ kind: 'custom', from: '2026-01-11', to: '2026-01-20' }, 'previous')).toEqual({ kind: 'custom', from: '2026-01-01', to: '2026-01-10' })
    expect(comparePeriod({ kind: 'custom', from: '2024-02-29', to: '2024-03-10' }, 'lastYear')).toEqual({ kind: 'custom', from: '2023-02-28', to: '2023-03-10' })
  })
})

describe('monthsOf', () => {
  it('cuts the first and last month to the period', () => {
    expect(monthsOf({ from: '2026-01-15', to: '2026-03-10' })).toEqual([
      { from: '2026-01-15', to: '2026-01-31' }, { from: '2026-02-01', to: '2026-02-28' }, { from: '2026-03-01', to: '2026-03-10' },
    ])
    expect(monthsOf(q4)).toHaveLength(3)
  })

  it('allows a column per month for two to twelve months', () => {
    expect(perMonthAllowed(q4)).toBe(true)
    expect(perMonthAllowed({ kind: 'month', from: '2026-11-01', to: '2026-11-30' })).toBe(false)
    expect(perMonthAllowed({ kind: 'custom', from: '2025-01-01', to: '2026-01-31' })).toBe(false)
  })
})

describe('balanceColumns', () => {
  it('is the period end, next to the compared period end', () => {
    expect(balanceColumns(state(q4)).map(c => c.date)).toEqual(['2026-12-31'])
    expect(balanceColumns(state(q4, false, 'lastYear')).map(c => c.date)).toEqual(['2026-12-31', '2025-12-31'])
  })

  it('per month is each month end, each next to its compared month', () => {
    expect(balanceColumns(state(q4, true)).map(c => c.date)).toEqual(['2026-10-31', '2026-11-30', '2026-12-31'])
    const cols = balanceColumns(state(q4, true, 'previous'))
    expect(cols.map(c => c.date)).toEqual(['2026-10-31', '2026-07-31', '2026-11-30', '2026-08-31', '2026-12-31', '2026-09-30'])
    expect(cols.map(c => c.compared)).toEqual([false, true, false, true, false, true])
  })

  it('a year by month next to last year is 24 columns', () => {
    expect(balanceColumns(state({ kind: 'year', from: '2026-01-01', to: '2026-12-31' }, true, 'lastYear'))).toHaveLength(24)
  })

  it('ignores per month where it is not allowed', () => {
    expect(balanceColumns(state({ kind: 'month', from: '2026-11-01', to: '2026-11-30' }, true)).map(c => c.date)).toEqual(['2026-11-30'])
  })
})

describe('profitColumns', () => {
  it('is the period, next to the compared one', () => {
    expect(profitColumns(state(q4, false, 'previous')).map(c => [c.from, c.to])).toEqual([['2026-10-01', '2026-12-31'], ['2026-07-01', '2026-09-30']])
  })

  it('per month is each month and a total, each next to its compared one', () => {
    const cols = profitColumns(state(q4, true, 'lastYear'))
    expect(cols.map(c => c.from)).toEqual(['2026-10-01', '2025-10-01', '2026-11-01', '2025-11-01', '2026-12-01', '2025-12-01', '2026-10-01', '2025-10-01'])
    expect(cols.map(c => c.total)).toEqual([false, false, false, false, false, false, true, true])
    expect(profitColumns(state({ kind: 'year', from: '2026-01-01', to: '2026-12-31' }, true, 'lastYear'))).toHaveLength(26)
  })

  it('puts a compared period with another number of months after the period', () => {
    const cols = profitColumns(state({ kind: 'custom', from: '2026-01-31', to: '2026-03-01' }, true, 'previous'))
    expect(cols.filter(c => !c.compared).map(c => c.from)).toEqual(['2026-01-31', '2026-02-01', '2026-03-01', '2026-01-31'])
    expect(cols.slice(0, 4).every(c => !c.compared)).toBe(true)
    expect(cols[cols.length - 1]).toMatchObject({ compared: true, total: true })
  })
})

describe('asOf', () => {
  it('is the period end, or today while the period runs', () => {
    expect(asOf(q4, TODAY)).toBe(TODAY)
    expect(asOf({ kind: 'quarter', from: '2026-01-01', to: '2026-03-31' }, TODAY)).toBe('2026-03-31')
  })
})

describe('parseState and carryPeriod', () => {
  it('reads the period, the month columns and the comparison from the query', () => {
    expect(parseState(new URLSearchParams('period=2026-Q4&months=1&compare=lastYear'), TODAY)).toEqual(state(q4, true, 'lastYear'))
    expect(parseState(new URLSearchParams('compare=whenever'), TODAY)).toEqual({ ...DEFAULT_STATE(TODAY) })
  })

  it('carries only the period keys to another report', () => {
    expect(carryPeriod('?period=2026-Q4&months=1&compare=previous&tab=x')).toBe('?period=2026-Q4&months=1&compare=previous')
    expect(carryPeriod('?tab=x')).toBe('')
  })
})
