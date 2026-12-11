import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { CalendarRange, ChevronLeft, ChevronRight, Search } from 'lucide-react'
import type { PackedKind } from '../../oms/api'
import { useDateFormat } from '../../format/DateFormatProvider'
import { addDays, formatShortCalendarDay } from '../../format/calendarDay'

// What the Packed tab lists, as the URL holds it: from null is today, to
// null is a single day.
export interface PackedFilterState {
  from: string | null
  to: string | null
  kind: PackedKind | null
  q: string
}

interface Props {
  filter: PackedFilterState
  // The days the server listed (from..to, today filled in).
  listedFrom: string | null
  listedTo: string | null
  onDays: (from: string | null, to: string | null) => void
  onKind: (kind: PackedKind | null) => void
  onSearch: (q: string) => void
}

const SEARCH_DELAY_MS = 300
const DAY_BUTTON = 'p-1.5 rounded-md text-ink-3 hover:bg-hover hover:text-ink disabled:opacity-40'
const CHIP = 'px-2 py-1 rounded-full text-2xs font-semibold transition-colors'
const DATE_INPUT = 'min-w-0 w-full rounded-md border border-line bg-raised px-1.5 py-1 text-2xs text-ink'

// The Packed tab's filters: a day (stepped) or a range of days, regular or
// frozen orders, and a search on order number or customer.
export function PackedFilters({ filter, listedFrom, listedTo, onDays, onKind, onSearch }: Props) {
  const { t, i18n } = useTranslation('packing')
  const dates = useDateFormat()
  const today = dates.today()
  const [ranging, setRanging] = useState(Boolean(filter.to))
  const [q, setQ] = useState(filter.q)
  const day = listedFrom
  const range = ranging || Boolean(filter.to)

  useEffect(() => setQ(filter.q), [filter.q])
  useEffect(() => {
    if (q === filter.q) return
    const timer = setTimeout(() => onSearch(q), SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
  }, [q, filter.q, onSearch])

  const kindChip = (kind: PackedKind | null, label: string) => (
    <button key={kind ?? 'all'} type="button" aria-pressed={filter.kind === kind} onClick={() => onKind(kind)}
      className={clsx(CHIP, filter.kind === kind ? 'bg-accent-solid text-white' : 'bg-fill text-ink-3 hover:bg-hover hover:text-ink')}>
      {label}
    </button>
  )

  return (
    <div className="border-b border-line">
      {range ? (
        <div className="grid grid-cols-[auto_1fr_auto] items-center gap-x-2 gap-y-1 px-3 py-2">
          <label htmlFor="packed-from" className="text-2xs font-semibold text-ink-3">{t('packed.from')}</label>
          <input id="packed-from" type="date" className={DATE_INPUT} value={listedFrom ?? ''} max={today}
            onChange={e => e.target.value && onDays(e.target.value, listedTo && listedTo >= e.target.value ? listedTo : e.target.value)} />
          <button type="button" onClick={() => { setRanging(false); onDays(null, null) }} className="row-span-2 px-1.5 py-1 rounded-md text-2xs font-semibold text-accent hover:bg-hover">{t('packed.today')}</button>
          <label htmlFor="packed-to" className="text-2xs font-semibold text-ink-3">{t('packed.to')}</label>
          <input id="packed-to" type="date" className={DATE_INPUT} value={listedTo ?? ''} min={listedFrom ?? undefined} max={today}
            onChange={e => e.target.value && onDays(listedFrom, e.target.value)} />
        </div>
      ) : (
        <div className="flex items-center gap-1 px-3 py-2">
          <button type="button" className={DAY_BUTTON} disabled={!day} onClick={() => day && onDays(addDays(day, -1), null)} aria-label={t('packed.prevDay')}><ChevronLeft size={14} /></button>
          <span className="flex-1 text-center text-xs font-semibold text-ink">{day ? formatShortCalendarDay(day, i18n.language) : '…'}</span>
          <button type="button" className={DAY_BUTTON} disabled={!day || day >= today} onClick={() => day && onDays(addDays(day, 1) >= today ? null : addDays(day, 1), null)} aria-label={t('packed.nextDay')}><ChevronRight size={14} /></button>
          {day && day !== today && (
            <button type="button" onClick={() => onDays(null, null)} className="px-2 py-1 rounded-md text-2xs font-semibold text-accent hover:bg-hover">{t('packed.today')}</button>
          )}
          <button type="button" className={DAY_BUTTON} onClick={() => setRanging(true)} aria-label={t('packed.range')} title={t('packed.range')}><CalendarRange size={14} /></button>
        </div>
      )}
      <div className="px-3 pb-2">
        <label className="flex items-center gap-1.5 rounded-md border border-line bg-raised px-2 py-1">
          <Search size={12} className="text-ink-4" aria-hidden />
          <input type="search" value={q} onChange={e => setQ(e.target.value)} placeholder={t('packed.search')} aria-label={t('packed.search')}
            className="min-w-0 flex-1 bg-transparent text-xs text-ink outline-none placeholder:text-ink-4" />
        </label>
      </div>
      <div role="group" aria-label={t('packed.kind')} className="flex flex-wrap gap-1 px-3 pb-2">
        {kindChip(null, t('packed.kindAll'))}
        {kindChip('regular', t('packed.kindRegular'))}
        {kindChip('frozen', t('packed.kindFrozen'))}
      </div>
    </div>
  )
}
