import { describe, expect, it } from 'vitest'
import {
  balanceColumns, carryPeriod, firstDay, lastDay, monthOf, parsePeriod, partsOf, periodValue, profitColumns, readFilter, shiftRange,
  untilDate, writeFilter, type ReportFilter,
} from '../reportFilter'

const TODAY = '2026-11-14'
const m = (y: number, mo: number) => monthOf(y, mo)

describe('periods as months', () => {
  it('reads the named periods from today and ranges of months', () => {
    expect(parsePeriod('this_quarter', TODAY)).toEqual({ from: m(2026, 10), to: m(2026, 12) })
    expect(parsePeriod('prev_month', TODAY)).toEqual({ from: m(2026, 10), to: m(2026, 10) })
    expect(parsePeriod('this_year', TODAY)).toEqual({ from: m(2026, 1), to: m(2026, 12) })
    expect(parsePeriod('prev_year', TODAY)).toEqual({ from: m(2025, 1), to: m(2025, 12) })
    expect(parsePeriod('202512..202603', TODAY)).toEqual({ from: m(2025, 12), to: m(2026, 3) })
    expect(parsePeriod('202603..202512', TODAY)).toBeNull()
    expect(parsePeriod('2026-Q1', TODAY)).toBeNull()
  })

  it('writes a period by its name when it has one', () => {
    expect(periodValue({ from: m(2026, 10), to: m(2026, 12) }, TODAY)).toBe('this_quarter')
    expect(periodValue({ from: m(2026, 1), to: m(2026, 3) }, TODAY)).toBe('202601..202603')
  })

  it('knows the first and last day of a month', () => {
    expect(firstDay(m(2026, 2))).toBe('2026-02-01')
    expect(lastDay(m(2026, 2))).toBe('2026-02-28')
    expect(lastDay(m(2025, 12))).toBe('2025-12-31')
  })

  it('steps a period by its own length', () => {
    expect(shiftRange({ from: m(2026, 1), to: m(2026, 3) }, -1)).toEqual({ from: m(2025, 10), to: m(2025, 12) })
    expect(shiftRange({ from: m(2026, 5), to: m(2026, 5) }, 1)).toEqual({ from: m(2026, 6), to: m(2026, 6) })
  })

  it('splits a period into calendar months, quarters or years', () => {
    const r = { from: m(2025, 11), to: m(2026, 4) }
    expect(partsOf(r, 'month')).toHaveLength(6)
    expect(partsOf(r, 'quarter')).toEqual([
      { from: m(2025, 11), to: m(2025, 12) }, { from: m(2026, 1), to: m(2026, 3) }, { from: m(2026, 4), to: m(2026, 4) },
    ])
    expect(partsOf(r, 'year')).toEqual([{ from: m(2025, 11), to: m(2025, 12) }, { from: m(2026, 1), to: m(2026, 4) }])
    expect(partsOf(r, 'none')).toEqual([r])
  })
})

const filter = (over: Partial<ReportFilter> = {}): ReportFilter => ({
  kind: 'granular', range: { from: m(2026, 1), to: m(2026, 3) }, granularity: 'month', order: 'alphabetical', ...over,
})

describe('report columns', () => {
  it('puts the balance sheet at the start of the period and at the end of each part', () => {
    expect(balanceColumns(filter()).map(c => c.date)).toEqual(['2025-12-31', '2026-01-31', '2026-02-28', '2026-03-31'])
    expect(balanceColumns(filter({ granularity: 'quarter' })).map(c => c.date)).toEqual(['2025-12-31', '2026-03-31'])
    const opening = balanceColumns(filter())[0]
    expect(opening.span).toEqual({ from: '2025-12-01', to: '2025-12-31' })
  })

  it('puts the balance sheet without comparison at the end of the period only', () => {
    expect(balanceColumns(filter({ granularity: 'none' }))).toEqual([{ date: '2026-03-31', span: { from: '2026-01-01', to: '2026-03-31' } }])
  })

  it('gives the profit and loss a column per part', () => {
    expect(profitColumns(filter({ granularity: 'quarter', range: { from: m(2026, 1), to: m(2026, 12) } }))).toEqual([
      { from: '2026-01-01', to: '2026-03-31' }, { from: '2026-04-01', to: '2026-06-30' },
      { from: '2026-07-01', to: '2026-09-30' }, { from: '2026-10-01', to: '2026-12-31' },
    ])
  })

  it('takes a position at the end of its month, or today in the month running', () => {
    expect(untilDate(filter({ kind: 'until', range: { from: m(2026, 6), to: m(2026, 6) } }), TODAY)).toBe('2026-06-30')
    expect(untilDate(filter({ kind: 'until', range: { from: m(2026, 11), to: m(2026, 11) } }), TODAY)).toBe(TODAY)
  })
})

describe('the filter in the address', () => {
  it('defaults to this quarter per month for a report in columns', () => {
    expect(readFilter(new URLSearchParams(''), 'granular', TODAY)).toEqual(filter({ range: { from: m(2026, 10), to: m(2026, 12) } }))
  })

  it('looks back from this month for a position', () => {
    const f = readFilter(new URLSearchParams(''), 'until', TODAY)
    expect(f.range).toEqual({ from: m(2026, 11), to: m(2026, 11) })
    expect(f.granularity).toBeUndefined()
    // A period of several months looks back from its last.
    expect(readFilter(new URLSearchParams('period=202601..202603'), 'until', TODAY).range).toEqual({ from: m(2026, 3), to: m(2026, 3) })
  })

  it('reads what it says and ignores what it does not know', () => {
    const f = readFilter(new URLSearchParams('period=202601..202606&granularity=quarter&order=code'), 'granular', TODAY)
    expect(f).toEqual(filter({ range: { from: m(2026, 1), to: m(2026, 6) }, granularity: 'quarter', order: 'code' }))
    expect(readFilter(new URLSearchParams('period=x&granularity=week&order=y'), 'granular', TODAY)).toEqual(readFilter(new URLSearchParams(''), 'granular', TODAY))
  })

  it('writes the filter, keeping the rest of the address', () => {
    const q = writeFilter(new URLSearchParams('tab=1'), filter({ granularity: 'none', order: 'rgs' }), TODAY)
    expect(q.toString()).toBe('tab=1&period=202601..202603&granularity=none&order=rgs')
    expect(writeFilter(new URLSearchParams(''), filter({ range: { from: m(2026, 10), to: m(2026, 12) } }), TODAY).toString())
      .toBe('period=this_quarter&granularity=month')
  })

  it('carries the period, the columns and the order to another report', () => {
    expect(carryPeriod('?period=202601..202603&granularity=year&order=code&tab=x')).toBe('?period=202601..202603&granularity=year&order=code')
    expect(carryPeriod('?tab=x')).toBe('')
  })
})
