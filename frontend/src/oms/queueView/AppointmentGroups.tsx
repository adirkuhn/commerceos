import { Fragment, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CalendarClock } from 'lucide-react'
import { deliveryDayText, deliverySlotText } from '../../deliveries/localDelivery'
import { groupByAppointment, type QueueView } from './queueView'
import type { LocalDelivery } from '../../deliveries/types'

interface Booked {
  sales_order: { id: string; local_delivery?: LocalDelivery | null }
}

// A queue's rows; in the frozen view under a heading per delivery day and
// slot, orders without an appointment last.
// inList: the rows are <li>s, so each heading sits in an <li> too.
// headingAction: a control in each heading, given the group's rows and its
// title ("Fri 12 Dec 09:00–12:00").
export function AppointmentGroups<T extends Booked>({ view, entries, inList = false, headingAction, children }: {
  view: QueueView; entries: readonly T[]; inList?: boolean; headingAction?: (entries: readonly T[], title: string) => ReactNode; children: (entry: T) => ReactNode
}) {
  const { t, i18n } = useTranslation('orders')
  if (view !== 'frozen') return <>{entries.map(e => <Fragment key={e.sales_order.id}>{children(e)}</Fragment>)}</>
  return (
    <>
      {groupByAppointment(entries).map(g => {
        const slot = g.delivery ? deliverySlotText(g.delivery) : ''
        const title = g.delivery ? deliveryDayText(g.delivery.date, i18n.language) : t('queueView.notScheduled')
        const heading = (
            <h3 className="sticky top-0 z-10 flex items-center gap-1.5 px-4 py-1.5 bg-sunken border-b border-line text-2xs font-bold text-ink-2" data-testid="appointment-group">
              <CalendarClock size={11} className="text-accent shrink-0" aria-hidden />
              <span>{title}</span>
              {slot && <span className="font-medium text-ink-4 tabular-nums">{slot}</span>}
              <span className="ml-auto font-medium text-ink-4 tabular-nums">{g.entries.length}</span>
              {headingAction?.(g.entries, [title, slot].filter(Boolean).join(' '))}
            </h3>
        )
        return (
          <Fragment key={g.key ?? 'none'}>
            {inList ? <li className="sticky top-0 z-10">{heading}</li> : heading}
            {g.entries.map(e => <Fragment key={e.sales_order.id}>{children(e)}</Fragment>)}
          </Fragment>
        )
      })}
    </>
  )
}
