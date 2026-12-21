import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AssignCourierBar } from '../deliveries/couriers/AssignCourierBar'
import type { Courier } from '../deliveries/courierTypes'

// Who delivers each order in the Frozen queue, from useOrderCouriers.
export interface QueueCouriers {
  token: string
  couriers: Courier[]
  // order id -> courier name
  names: Map<string, string>
  // order id -> courier id, for the courier's hover card
  courierOf?: Map<string, string>
  refresh: () => void
}

// Gives the ticked frozen orders to a courier (on a day: their booked one,
// else today, editable), or takes them off theirs;
// sits under the queue's pick-list row while orders are ticked.
export function QueueCourierBar({ couriers, orderIds, orderDays }: { couriers: QueueCouriers; orderIds: string[]; orderDays?: (string | null | undefined)[] }) {
  const { t } = useTranslation('deliveries')
  const [notice, setNotice] = useState('')
  if (orderIds.length === 0) return null
  return (
    <div className="space-y-1.5 pt-1 border-t border-line" data-testid="queue-courier-bar">
      <p className="text-2xs font-semibold text-ink-3">{t('couriers.assign.ticked', { count: orderIds.length })}</p>
      <AssignCourierBar token={couriers.token} orderIds={orderIds} orderDays={orderDays} couriers={couriers.couriers} layout="stacked"
        onDone={message => { setNotice(message); couriers.refresh() }} />
      {notice && <p role="status" className="text-2xs text-ink-2">{notice}</p>}
    </div>
  )
}
