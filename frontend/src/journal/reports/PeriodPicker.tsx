import { useCallback, useMemo } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { useDateFormat } from '../../format/DateFormatProvider'
import { input, secondary } from '../../bank/ui'
import { today } from '../lines'
import {
  COMPARE_MODES, MAX_MONTH_COLUMNS, parseState, PERIOD_KINDS, perMonthAllowed, stepPeriod, switchKind, writeState,
  type CompareMode, type PeriodKind, type PeriodState, type ReportPeriod, type Span,
} from './reportPeriod'

// usePeriodState is the reports' period, kept in the query string. Each
// change is a step Back undoes.
export function usePeriodState(): [PeriodState, (s: PeriodState) => void] {
  const [params, setParams] = useSearchParams()
  const now = today()
  const raw = params.toString()
  const state = useMemo(() => parseState(new URLSearchParams(raw), now), [raw, now])
  const set = useCallback((s: PeriodState) => setParams(prev => writeState(prev, s, now)), [setParams, now])
  return [state, set]
}

// usePeriodNames names periods and their columns in the screen's language.
export function usePeriodNames() {
  const { t, i18n } = useTranslation('journal')
  const { formatDate, formatMonthYear } = useDateFormat()
  return useMemo(() => {
    const monthName = (d: string) => formatMonthYear(d)
    const range = (s: Span) => `${formatDate(s.from)} – ${formatDate(s.to)}`
    const isWholeMonth = (s: Span) => s.from.endsWith('-01') && monthOf(s.from) === monthOf(s.to) && nextDay(s.to).endsWith('-01')
    // period names a picked period.
    const period = (p: ReportPeriod) => {
      const [y, m] = p.from.split('-').map(Number)
      switch (p.kind) {
        case 'month': return monthName(p.from)
        case 'quarter': return t('reports.picker.quarterName', { q: Math.floor((m - 1) / 3) + 1, year: y })
        case 'year': return String(y)
        default: return range(p)
      }
    }
    // column names a profit and loss column: a whole month by its name.
    const column = (s: Span) => (isWholeMonth(s) ? monthName(s.from) : range(s))
    return { period, column, date: formatDate }
  }, [t, i18n.language, formatDate, formatMonthYear])
}

const monthOf = (d: string) => d.slice(0, 7)
const nextDay = (d: string) => {
  const t = new Date(`${d}T00:00:00Z`)
  t.setUTCDate(t.getUTCDate() + 1)
  return t.toISOString().slice(0, 10)
}

// PeriodPicker chooses the reports' period: its kind, stepping back and
// forward, any range of days, and -- for the statements -- a column per
// month and a period to compare with. Position reports (columns false)
// say which day they are taken on instead.
export function PeriodPicker({ state, onChange, columns, asOfDay }: {
  state: PeriodState
  onChange: (s: PeriodState) => void
  // columns offers the month columns and the comparison.
  columns: boolean
  // asOfDay is the day a position report is taken on.
  asOfDay?: string
}) {
  const { t } = useTranslation('journal')
  const names = usePeriodNames()
  const p = state.period
  const set = (patch: Partial<PeriodState>) => onChange({ ...state, ...patch })
  const setPeriod = (period: ReportPeriod) => set({ period })
  const monthsOk = perMonthAllowed(p)
  return (
    <div className="flex flex-wrap items-end gap-3" role="group" aria-label={t('reports.picker.label')}>
      <label className="text-2xs text-ink-4">{t('reports.picker.kind')}
        <select value={p.kind} onChange={e => setPeriod(switchKind(p, e.target.value as PeriodKind, today()))} className={`${input} mt-0.5 w-32 block`}>
          {PERIOD_KINDS.map(k => <option key={k} value={k}>{t(`reports.picker.kinds.${k}`)}</option>)}
        </select>
      </label>
      {p.kind === 'custom' ? (
        <>
          <label className="text-2xs text-ink-4">{t('period.from')}
            <input type="date" value={p.from} max={p.to} onChange={e => e.target.value && e.target.value <= p.to && setPeriod({ ...p, from: e.target.value })}
              className={`${input} mt-0.5 w-36 block`} />
          </label>
          <label className="text-2xs text-ink-4">{t('period.to')}
            <input type="date" value={p.to} min={p.from} onChange={e => e.target.value && e.target.value >= p.from && setPeriod({ ...p, to: e.target.value })}
              className={`${input} mt-0.5 w-36 block`} />
          </label>
        </>
      ) : (
        <div className="flex items-center gap-1">
          <button type="button" className={secondary} aria-label={t('reports.picker.previous')} onClick={() => setPeriod(stepPeriod(p, -1))}>
            <ChevronLeft size={13} aria-hidden />
          </button>
          <span className="min-w-28 text-center text-xs font-medium text-ink" data-testid="report-period">{names.period(p)}</span>
          <button type="button" className={secondary} aria-label={t('reports.picker.next')} onClick={() => setPeriod(stepPeriod(p, 1))}>
            <ChevronRight size={13} aria-hidden />
          </button>
        </div>
      )}
      {columns ? (
        <>
          <label className="flex items-center gap-1.5 text-xs text-ink-3 pb-1.5" title={monthsOk ? undefined : t('reports.picker.perMonthHint', { max: MAX_MONTH_COLUMNS })}>
            <input type="checkbox" checked={state.perMonth && monthsOk} disabled={!monthsOk} onChange={e => set({ perMonth: e.target.checked })} />
            {t('reports.picker.perMonth')}
          </label>
          <label className="text-2xs text-ink-4">{t('reports.picker.compareWith')}
            <select value={state.compare} onChange={e => set({ compare: e.target.value as CompareMode })} className={`${input} mt-0.5 w-52 block`}>
              {COMPARE_MODES.map(c => <option key={c} value={c}>{t(`reports.picker.compare.${c}`)}</option>)}
            </select>
          </label>
        </>
      ) : asOfDay && (
        <p className="text-xs text-ink-4 pb-1.5" data-testid="report-as-of">{t('reports.picker.asOf', { date: names.date(asOfDay) })}</p>
      )}
    </div>
  )
}
