// The filter the bookkeeping reports share: a period of whole months,
// what a column covers (a month, a quarter, a year, or the whole period),
// and the order of the accounts. It lives in the address (period,
// granularity, order) so a link, a refresh and Back show the same report,
// and moving between reports keeps it.
//
// A month is a number counted from year 0 (year * 12 + month - 1), so
// ranges compare and step as numbers. Days are "yyyy-mm-dd" strings.

export interface MonthRange {
  from: number
  to: number
}

// Granularity is what a column covers; none is one column over the whole
// period (the balance sheet's "No comparison").
export type Granularity = 'month' | 'quarter' | 'year' | 'none'
export const GRANULARITIES: Granularity[] = ['month', 'quarter', 'year']

// Order sorts the accounts: by name, by account code, or by the chart
// scheme's (RGS) code.
export type Order = 'alphabetical' | 'code' | 'rgs'
export const ORDERS: Order[] = ['alphabetical', 'code', 'rgs']

// FilterKind: a report in columns over a period (the statements), or a
// position looking back from the end of a month (debtors, creditors,
// stock).
export type FilterKind = 'granular' | 'until'

export interface ReportFilter {
  kind: FilterKind
  range: MonthRange
  // Only a report in columns has one.
  granularity?: Granularity
  order: Order
}

export interface Span {
  from: string
  to: string
}

// A balance sheet column: the balance at the end of date. span is the
// part of the period it closes, what its amounts look into.
export interface BalanceColumn {
  date: string
  span: Span
}

export const monthOf = (year: number, month: number) => year * 12 + month - 1
export const yearOfMonth = (m: number) => Math.floor(m / 12)
// monthNumber is 1 for January.
export const monthNumber = (m: number) => (m % 12) + 1

const pad = (n: number) => String(n).padStart(2, '0')

export const firstDay = (m: number) => `${yearOfMonth(m)}-${pad(monthNumber(m))}-01`

export function lastDay(m: number): string {
  const d = new Date(Date.UTC(yearOfMonth(m), monthNumber(m), 0))
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}

export const spanOf = (r: MonthRange): Span => ({ from: firstDay(r.from), to: lastDay(r.to) })

const monthOfDay = (day: string) => monthOf(Number(day.slice(0, 4)), Number(day.slice(5, 7)))

// The named periods, in the order they are preferred when writing one.
const NAMED = ['this_year', 'prev_year', 'this_quarter', 'prev_quarter', 'this_month', 'prev_month'] as const

function namedRange(name: string, today: string): MonthRange | null {
  const now = monthOfDay(today)
  const quarter = now - (now % 3)
  const year = now - (now % 12)
  switch (name) {
    case 'this_month': return { from: now, to: now }
    case 'prev_month': return { from: now - 1, to: now - 1 }
    case 'this_quarter': return { from: quarter, to: quarter + 2 }
    case 'prev_quarter': return { from: quarter - 3, to: quarter - 1 }
    case 'this_year': return { from: year, to: year + 11 }
    case 'prev_year': return { from: year - 12, to: year - 1 }
    default: return null
  }
}

const digits = (m: number) => `${yearOfMonth(m)}${pad(monthNumber(m))}`

// parsePeriod reads this_quarter and the like, or 202601..202603; null
// for anything else.
export function parsePeriod(period: string, today: string): MonthRange | null {
  const named = namedRange(period, today)
  if (named) return named
  const found = /^(\d{4})(\d{2})\.\.(\d{4})(\d{2})$/.exec(period)
  if (!found) return null
  const [, y1, m1, y2, m2] = found.map(Number)
  if (m1 < 1 || m1 > 12 || m2 < 1 || m2 > 12) return null
  const r = { from: monthOf(y1, m1), to: monthOf(y2, m2) }
  return r.from <= r.to ? r : null
}

// periodValue writes a period by its name when it has one.
export function periodValue(r: MonthRange, today: string): string {
  const name = NAMED.find(n => {
    const x = namedRange(n, today)
    return x?.from === r.from && x.to === r.to
  })
  return name ?? `${digits(r.from)}..${digits(r.to)}`
}

// shiftRange is the period as long again before (-1) or after (1).
export function shiftRange(r: MonthRange, by: number): MonthRange {
  const length = r.to - r.from + 1
  return { from: r.from + by * length, to: r.to + by * length }
}

export const isQuarter = (r: MonthRange) => r.from % 3 === 0 && r.to === r.from + 2
export const isYear = (r: MonthRange) => r.from % 12 === 0 && r.to === r.from + 11

// partsOf splits a period at the calendar's months, quarters or years.
export function partsOf(r: MonthRange, g: Granularity): MonthRange[] {
  if (g === 'none') return [r]
  const size = g === 'month' ? 1 : g === 'quarter' ? 3 : 12
  const out: MonthRange[] = []
  for (let at = r.from; at <= r.to;) {
    const end = Math.min(at - (at % size) + size - 1, r.to)
    out.push({ from: at, to: end })
    at = end + 1
  }
  return out
}

// balanceColumns: without comparison the end of the period; otherwise
// its start (the end of the month before) and the end of each part.
export function balanceColumns(f: ReportFilter): BalanceColumn[] {
  const g = f.granularity ?? 'none'
  if (g === 'none') return [{ date: lastDay(f.range.to), span: spanOf(f.range) }]
  const before = { from: f.range.from - 1, to: f.range.from - 1 }
  return [before, ...partsOf(f.range, g)].map(p => ({ date: lastDay(p.to), span: spanOf(p) }))
}

// profitColumns is a column per part of the period.
export function profitColumns(f: ReportFilter): Span[] {
  return partsOf(f.range, f.granularity ?? 'none').map(spanOf)
}

// untilDate is the day a position is taken on: the end of its month, or
// today in the month still running.
export function untilDate(f: ReportFilter, today: string): string {
  const end = lastDay(f.range.to)
  return today >= firstDay(f.range.to) && today < end ? today : end
}

const DEFAULT_PERIOD: Record<FilterKind, string> = { granular: 'this_quarter', until: 'this_month' }

export function readFilter(q: URLSearchParams, kind: FilterKind, today: string): ReportFilter {
  const asked = parsePeriod(q.get('period') ?? '', today) ?? namedRange(DEFAULT_PERIOD[kind], today)!
  const g = q.get('granularity') as Granularity | null
  const o = q.get('order') as Order | null
  const order = o && ORDERS.includes(o) ? o : 'alphabetical'
  if (kind === 'until') return { kind, range: { from: asked.to, to: asked.to }, order }
  return { kind, range: asked, granularity: g && (g === 'none' || GRANULARITIES.includes(g)) ? g : 'month', order }
}

// writeFilter puts f in q, keeping what else q says.
export function writeFilter(q: URLSearchParams, f: ReportFilter, today: string): URLSearchParams {
  const out = new URLSearchParams(q)
  out.set('period', periodValue(f.range, today))
  if (f.granularity) out.set('granularity', f.granularity)
  if (f.order !== 'alphabetical') out.set('order', f.order)
  else out.delete('order')
  return out
}

// The address keys the filter lives in.
export const FILTER_KEYS = ['period', 'granularity', 'order'] as const

// carryPeriod is the part of an address another report takes along.
export function carryPeriod(search: string): string {
  const q = new URLSearchParams(search)
  const out = new URLSearchParams()
  for (const k of FILTER_KEYS) {
    const v = q.get(k)
    if (v) out.set(k, v)
  }
  const s = out.toString()
  return s ? `?${s}` : ''
}
