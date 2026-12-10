import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { deliveryDayText } from '../../deliveries/localDelivery'
import { appointmentDays, NOT_SCHEDULED } from './queueView'
import type { QueueViewState } from './useQueueView'
import type { LocalDelivery } from '../../deliveries/types'

interface Booked {
  sales_order: { local_delivery?: LocalDelivery | null }
}

const CHIP = 'shrink-0 px-2 py-1 rounded-full text-2xs font-semibold tabular-nums transition-colors'

// The Frozen tab's delivery-day chips -- pick tomorrow to pack the day
// before. entries is the whole frozen queue (unfiltered), for the counts.
export function AppointmentDayFilter({ state, entries }: { state: QueueViewState; entries: readonly Booked[] }) {
  const { t, i18n } = useTranslation('orders')
  if (state.tab !== 'frozen') return null
  const days = appointmentDays(entries)
  const chip = (day: string | null, label: string, count: number) => (
    <button key={day ?? 'all'} type="button" aria-pressed={state.day === day} onClick={() => state.setDay(day)}
      className={clsx(CHIP, state.day === day ? 'bg-accent-solid text-white' : 'bg-fill text-ink-3 hover:bg-hover hover:text-ink')}>
      {label} <span className="opacity-70">{count}</span>
    </button>
  )
  return (
    <div role="group" aria-label={t('queueView.dayFilter')} className="flex flex-wrap gap-1 px-3 py-2 border-b border-line">
      {chip(null, t('queueView.allDays'), entries.length)}
      {days.map(d => chip(d.day, d.day === NOT_SCHEDULED ? t('queueView.notScheduled') : deliveryDayText(d.day, i18n.language), d.count))}
    </div>
  )
}
