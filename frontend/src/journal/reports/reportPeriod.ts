// The period the bookkeeping reports show: a month, a quarter, a year or
// any range of days, optionally a column per month, optionally next to
// the period before or the same period a year earlier. It lives in the
// query string (period, months, compare) so a link, a refresh and Back
// show the same report, and moving between reports keeps it.
//
// Days are "yyyy-mm-dd" strings, both ends inclusive; all arithmetic is
// on UTC dates so no timezone can move a day.

export type PeriodKind = 'month' | 'quarter' | 'year' | 'custom'
export type CompareMode = 'none' | 'previous' | 'lastYear'

export const PERIOD_KINDS: PeriodKind[] = ['month', 'quarter', 'year', 'custom']
export const COMPARE_MODES: CompareMode[] = ['none', 'previous', 'lastYear']

export interface ReportPeriod {
  kind: PeriodKind
  from: string
  to: string
}

export interface PeriodState {
  period: ReportPeriod
  perMonth: boolean
  compare: CompareMode
}

export interface Span {
  from: string
  to: string
}

// A balance sheet column: the balance at the end of date.
export interface BalanceColumn {
  date: string
  compared: boolean
}

// A profit and loss column: what moved from through to. total marks the
// whole period when the months have columns of their own.
export interface ProfitColumn extends Span {
  compared: boolean
  total: boolean
}

// The query keys the period lives in.
export const PERIOD_KEYS = ['period', 'months', 'compare'] as const

// A column per month is offered for 2 to 12 months: one month is its own
// column, more than a year is too wide to read.
export const MAX_MONTH_COLUMNS = 12

const pad = (n: number) => String(n).padStart(2, '0')
const day = (y: number, m: number, d: number) => {
  const t = new Date(Date.UTC(y, m - 1, d))
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`
}
const parts = (d: string) => d.split('-').map(Number) as [number, number, number]
// lastDay is the last day of month m (1-12) of year y; m may run over.
const lastDay = (y: number, m: number) => day(y, m + 1, 0)
const addDays = (d: string, n: number) => {
  const [y, m, dd] = parts(d)
  return day(y, m, dd + n)
}
const daysBetween = (from: string, to: string) => {
  const [y1, m1, d1] = parts(from)
  const [y2, m2, d2] = parts(to)
  return Math.round((Date.UTC(y2, m2 - 1, d2) - Date.UTC(y1, m1 - 1, d1)) / 86_400_000)
}
const isDay = (s: string) => /^\d{4}-\d{2}-\d{2}$/.test(s) && day(...parts(s)) === s

function month(y: number, m: number): ReportPeriod {
  const first = day(y, m, 1)
  const [yy, mm] = parts(first)
  return { kind: 'month', from: first, to: lastDay(yy, mm) }
}

function quarter(y: number, q: number): ReportPeriod {
  const first = day(y, (q - 1) * 3 + 1, 1)
  const [yy, mm] = parts(first)
  return { kind: 'quarter', from: first, to: lastDay(yy, mm + 2) }
}

const year = (y: number): ReportPeriod => ({ kind: 'year', from: `${y}-01-01`, to: `${y}-12-31` })

// periodOf is the period of kind holding d (a custom one is just d).
function periodOf(kind: PeriodKind, d: string): ReportPeriod {
  const [y, m] = parts(d)
  switch (kind) {
    case 'month': return month(y, m)
    case 'quarter': return quarter(y, Math.floor((m - 1) / 3) + 1)
    case 'year': return year(y)
    default: return { kind: 'custom', from: d, to: d }
  }
}

export const currentQuarter = (today: string): ReportPeriod => periodOf('quarter', today)

export const DEFAULT_STATE = (today: string): PeriodState => ({ period: currentQuarter(today), perMonth: false, compare: 'none' })

// parsePeriod reads "2026-11", "2026-Q4", "2026" or "2026-01-15..2026-03-10";
// anything else is the current quarter.
export function parsePeriod(raw: string | null, today: string): ReportPeriod {
  if (raw) {
    let m = /^(\d{4})-(\d{2})$/.exec(raw)
    if (m && +m[2] >= 1 && +m[2] <= 12) return month(+m[1], +m[2])
    m = /^(\d{4})-Q([1-4])$/.exec(raw)
    if (m) return quarter(+m[1], +m[2])
    if (/^\d{4}$/.test(raw)) return year(+raw)
    m = /^(\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})$/.exec(raw)
    if (m && isDay(m[1]) && isDay(m[2]) && m[1] <= m[2]) return { kind: 'custom', from: m[1], to: m[2] }
  }
  return currentQuarter(today)
}

export function formatPeriod(p: ReportPeriod): string {
  const [y, m] = parts(p.from)
  switch (p.kind) {
    case 'month': return `${y}-${pad(m)}`
    case 'quarter': return `${y}-Q${Math.floor((m - 1) / 3) + 1}`
    case 'year': return String(y)
    default: return `${p.from}..${p.to}`
  }
}

// stepPeriod is the next (1) or previous (-1) period of the same kind; a
// custom range moves by its own length.
export function stepPeriod(p: ReportPeriod, dir: 1 | -1): ReportPeriod {
  const [y, m] = parts(p.from)
  switch (p.kind) {
    case 'month': return month(y, m + dir)
    case 'quarter': return periodOf('quarter', day(y, m + 3 * dir, 1))
    case 'year': return year(y + dir)
    default: {
      const n = daysBetween(p.from, p.to) + 1
      return { kind: 'custom', from: addDays(p.from, n * dir), to: addDays(p.to, n * dir) }
    }
  }
}

// switchKind changes the kind of period: to the one holding today while
// today is inside the period, else the one holding its end. A custom
// range starts as the period it replaces.
export function switchKind(p: ReportPeriod, kind: PeriodKind, today: string): ReportPeriod {
  if (kind === 'custom') return { kind, from: p.from, to: p.to }
  const anchor = today >= p.from && today <= p.to ? today : p.to
  return periodOf(kind, anchor)
}

// sameDayLastYear keeps the end of February.
function sameDayLastYear(d: string): string {
  const [y, m, dd] = parts(d)
  return dd > 28 && m === 2 ? lastDay(y - 1, 2) : day(y - 1, m, dd)
}

// comparePeriod is the period compared with: the one before, or the
// same one a year earlier.
export function comparePeriod(p: ReportPeriod, mode: Exclude<CompareMode, 'none'>): ReportPeriod {
  if (mode === 'previous') return stepPeriod(p, -1)
  if (p.kind === 'custom') return { kind: 'custom', from: sameDayLastYear(p.from), to: sameDayLastYear(p.to) }
  const [y, m] = parts(p.from)
  return periodOf(p.kind, day(y - 1, m, 1))
}

// monthsOf is the period's months, the first and last cut to it.
export function monthsOf(p: Span): Span[] {
  const out: Span[] = []
  let from = p.from
  while (from <= p.to) {
    const [y, m] = parts(from)
    const end = lastDay(y, m)
    out.push({ from, to: end < p.to ? end : p.to })
    from = addDays(end, 1)
  }
  return out
}

export function perMonthAllowed(p: ReportPeriod): boolean {
  const n = monthsOf(p).length
  return n > 1 && n <= MAX_MONTH_COLUMNS
}

// pair lays out a period's columns next to the compared period's: one by
// one when both have as many, else the compared ones after.
function pair<T>(own: T[], other: T[] | null): T[] {
  if (!other) return own
  if (other.length !== own.length) return [...own, ...other]
  return own.flatMap((c, i) => [c, other[i]])
}

export function balanceColumns(s: PeriodState): BalanceColumn[] {
  const perMonth = s.perMonth && perMonthAllowed(s.period)
  const cols = (p: ReportPeriod, compared: boolean): BalanceColumn[] =>
    (perMonth ? monthsOf(p) : [p]).map(x => ({ date: x.to, compared }))
  const other = s.compare === 'none' ? null : cols(comparePeriod(s.period, s.compare), true)
  return pair(cols(s.period, false), other)
}

export function profitColumns(s: PeriodState): ProfitColumn[] {
  const perMonth = s.perMonth && perMonthAllowed(s.period)
  const whole = (p: Span, compared: boolean, total: boolean): ProfitColumn => ({ from: p.from, to: p.to, compared, total })
  const own = perMonth ? monthsOf(s.period).map(m => whole(m, false, false)) : [whole(s.period, false, false)]
  if (s.compare === 'none') return perMonth ? [...own, whole(s.period, false, true)] : own
  const cp = comparePeriod(s.period, s.compare)
  if (!perMonth) return [own[0], whole(cp, true, false)]
  const theirs = monthsOf(cp)
  if (theirs.length !== own.length) return [...own, whole(s.period, false, true), whole(cp, true, true)]
  return [...pair(own, theirs.map(m => whole(m, true, false))), whole(s.period, false, true), whole(cp, true, true)]
}

// asOf is the day a position report (debtors, creditors, stock) is taken
// on: the period's end, or today while the period is still running.
export function asOf(p: ReportPeriod, today: string): string {
  return today < p.to && today >= p.from ? today : p.to
}

export function parseState(q: URLSearchParams, today: string): PeriodState {
  const compare = q.get('compare') as CompareMode | null
  return {
    period: parsePeriod(q.get('period'), today),
    perMonth: q.get('months') === '1',
    compare: compare && COMPARE_MODES.includes(compare) ? compare : 'none',
  }
}

// writeState puts s in q, leaving out what is the default.
export function writeState(q: URLSearchParams, s: PeriodState, today: string): URLSearchParams {
  const out = new URLSearchParams(q)
  const p = formatPeriod(s.period)
  if (p === formatPeriod(currentQuarter(today))) out.delete('period')
  else out.set('period', p)
  if (s.perMonth) out.set('months', '1')
  else out.delete('months')
  if (s.compare === 'none') out.delete('compare')
  else out.set('compare', s.compare)
  return out
}

// carryPeriod is the part of a query string another report takes along.
export function carryPeriod(search: string): string {
  const q = new URLSearchParams(search)
  const out = new URLSearchParams()
  for (const k of PERIOD_KEYS) {
    const v = q.get(k)
    if (v) out.set(k, v)
  }
  const s = out.toString()
  return s ? `?${s}` : ''
}
