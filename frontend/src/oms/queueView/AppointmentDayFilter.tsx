import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { deliveryDayText } from '../../deliveries/localDelivery'
import { ALL_DAYS, NOT_SCHEDULED } from './queueView'
import type { QueueViewState } from './useQueueView'
import type { QueueDayCount } from '../types'

const CHIP = 'shrink-0 px-2 py-1 rounded-full text-2xs font-semibold tabular-nums transition-colors'

// The Frozen tab's delivery-day chips, counted on the server over the
// whole frozen queue -- pick tomorrow to pack the day before. listed is
// the day the list shows (the next delivery day unless one was picked).
export function AppointmentDayFilter({ state, days, listed }: { state: QueueViewState; days: readonly QueueDayCount[] | null; listed: string | null }) {
  const { t, i18n } = useTranslation('orders')
  if (state.tab !== 'frozen' || !days) return null
  const total = days.reduce((sum, d) => sum + d.count, 0)
  const chip = (day: string, label: string, count: number) => (
    <button key={day} type="button" aria-pressed={listed === day} onClick={() => state.setDay(day)}
      className={clsx(CHIP, listed === day ? 'bg-accent-solid text-white' : 'bg-fill text-ink-3 hover:bg-hover hover:text-ink')}>
      {label} <span className="opacity-70">{count}</span>
    </button>
  )
  return (
    <div role="group" aria-label={t('queueView.dayFilter')} className="flex flex-wrap gap-1 px-3 py-2 border-b border-line">
      {chip(ALL_DAYS, t('queueView.allDays'), total)}
      {days.map(d => d.date
        ? chip(d.date, deliveryDayText(d.date, i18n.language), d.count)
        : chip(NOT_SCHEDULED, t('queueView.notScheduled'), d.count))}
    </div>
  )
}
