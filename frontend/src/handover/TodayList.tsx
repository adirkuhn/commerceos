import { useTranslation } from 'react-i18next'
import { Printer } from 'lucide-react'
import { Fragment } from 'react'
import { useDateFormat } from '../format/DateFormatProvider'
import { EntityLink } from '../entities/EntityLink'
import type { Handover } from './types'
import { EntityHoverCard } from '../entities/EntityHoverCard'

interface Props {
  handovers: Handover[]
  nameFor: (userId: string) => string
  onPrint: (h: Handover) => void
}

// The handovers to this handler today: when, by whom, how many packages
// and which orders; each can be printed again.
export function TodayList({ handovers, nameFor, onPrint }: Props) {
  const { t } = useTranslation('shipping')
  const dates = useDateFormat()
  return (
    <section aria-label={t('handover.today')} className="rounded-lg border border-line bg-surface">
      <h2 className="px-4 py-2.5 border-b border-line text-xs font-semibold text-ink">{t('handover.today')}</h2>
      {handovers.length === 0 && <p className="px-4 py-3 text-2xs text-ink-4">{t('handover.todayEmpty')}</p>}
      <ul>
        {handovers.map(h => (
          <li key={h.id} className="flex items-start gap-3 px-4 py-2.5 border-b border-line last:border-b-0" data-testid="handover-today">
            <div className="min-w-0 flex-1">
              <p className="text-xs font-semibold text-ink tabular-nums">
                <EntityHoverCard type="user" id={h.created_by}>
                  {t('handover.todayLine', { time: dates.formatTime(h.created_at), count: h.items.length, name: nameFor(h.created_by) })}
                </EntityHoverCard>
              </p>
              <p className="text-2xs text-ink-3 tabular-nums truncate">{h.items.map((it, i) => (
                <Fragment key={it.shipment_id}>
                  {i > 0 && ', '}
                  <EntityLink type="order" id={it.sales_order_id} className="hover:underline">#{it.order_number}</EntityLink>
                </Fragment>
              ))}</p>
            </div>
            <button type="button" onClick={() => onPrint(h)} aria-label={t('handover.printAgain')} title={t('handover.printAgain')}
              className="shrink-0 w-11 h-11 sm:w-8 sm:h-8 flex items-center justify-center rounded-md border border-line text-ink-3 hover:bg-hover hover:text-ink">
              <Printer size={13} />
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}
