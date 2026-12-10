import { useTranslation } from 'react-i18next'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { monthOf, nextMonthOf, previousMonthOf } from './period'

type Period = { from: string; to: string }

const STEP = 'flex h-8 w-8 items-center justify-center rounded-lg border border-line bg-raised text-ink-3 hover:bg-hover hover:text-ink'
const DATE = 'h-8 px-2 rounded-lg bg-surface border border-line text-xs'

// The statement's period: a month back or forward, this month, or any
// from/to days.
export function PeriodBar({ from, to, today, onChange }: { from: string; to: string; today: string; onChange: (p: Period) => void }) {
  const { t } = useTranslation('deliveries')
  return (
    <div className="flex flex-wrap items-end gap-3 rounded-xl border border-line bg-raised px-4 py-3 print:hidden">
      <div className="flex items-center gap-1.5">
        <button type="button" className={STEP} aria-label={t('couriers.statement.prevMonth')} title={t('couriers.statement.prevMonth')} onClick={() => onChange(previousMonthOf(from))}>
          <ChevronLeft size={14} />
        </button>
        <button type="button" className="h-8 px-3 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink" onClick={() => onChange(monthOf(today))}>
          {t('couriers.statement.thisMonth')}
        </button>
        <button type="button" className={STEP} aria-label={t('couriers.statement.nextMonth')} title={t('couriers.statement.nextMonth')} onClick={() => onChange(nextMonthOf(from))}>
          <ChevronRight size={14} />
        </button>
      </div>
      <label className="text-xs"><span className="block text-2xs font-semibold text-ink-3 mb-0.5">{t('couriers.statement.from')}</span>
        <input type="date" value={from} onChange={e => { if (e.target.value) onChange({ from: e.target.value, to }) }} className={DATE} /></label>
      <label className="text-xs"><span className="block text-2xs font-semibold text-ink-3 mb-0.5">{t('couriers.statement.to')}</span>
        <input type="date" value={to} onChange={e => { if (e.target.value) onChange({ from, to: e.target.value }) }} className={DATE} /></label>
    </div>
  )
}
