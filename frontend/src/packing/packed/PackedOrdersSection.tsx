import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { CheckCircle2 } from 'lucide-react'
import { QueueViewTabs } from '../../oms/queueView/QueueViewTabs'
import type { QueueViewState } from '../../oms/queueView/useQueueView'
import { usePackedOrders } from '../../oms/hooks/usePackedOrders'
import { useOwnDeliveryCheck } from '../../deliveries/useOwnDelivery'
import { useQueryString } from '../../routing/useQueryState'
import { PackedOrdersList } from './PackedOrdersList'
import { PackedOrderPanel } from './PackedOrderPanel'

interface Props {
  token: string
  queueView: QueueViewState
  nameFor: (userId: string) => string
}

// The packing page's Packed tab: the day's packed orders (?day=, today
// when absent) and the one picked (?packed=; not ?order=, which starts packing), both in
// the URL.
export function PackedOrdersSection({ token, queueView, nameFor }: Props) {
  const { t } = useTranslation('packing')
  const [, setSearchParams] = useSearchParams()
  const [day] = useQueryString('day')
  const [orderId, setOrderId] = useQueryString('packed', { history: 'push' })
  const { packed, loading, error, refresh } = usePackedOrders(token, day, true)
  const ownDelivery = useOwnDeliveryCheck(token)
  const [panelError, setPanelError] = useState('')
  // Another day: its list, nothing picked yet (one URL step).
  const showDay = (d: string | null) => setSearchParams(prev => {
    const next = new URLSearchParams(prev)
    if (d) next.set('day', d)
    else next.delete('day')
    next.delete('packed')
    return next
  })
  const entry = packed?.entries.find(e => e.sales_order.id === orderId) ?? null

  return (
    <div className="flex h-full">
      <div className="w-64 border-r border-line bg-sunken flex flex-col overflow-hidden shrink-0">
        <div className="px-4 py-3 border-b border-line">
          <h2 className="caps-label-widest text-2xs font-bold text-ink">{t('packed.title')}</h2>
          <p className="text-xs font-semibold text-figure tabular-nums mt-1">{t('packed.count', { count: packed?.total ?? 0 })}</p>
        </div>
        <QueueViewTabs state={queueView} />
        <PackedOrdersList
          packed={packed} loading={loading} error={error} isOwnDelivery={e => ownDelivery(e.sales_order)}
          selectedId={orderId} nameFor={nameFor}
          onDay={showDay} onSelect={id => { setPanelError(''); setOrderId(id) }}
        />
      </div>
      <div className="flex-1 flex flex-col overflow-hidden">
        {panelError && <p role="alert" className="mx-6 mt-4 rounded-lg bg-danger/10 px-3 py-2 text-xs text-danger">{panelError}</p>}
        {entry
          ? <PackedOrderPanel key={entry.sales_order.id} token={token} entry={entry} nameFor={nameFor} onError={setPanelError} onLabelMade={refresh} />
          : (
            <div className="flex-1 flex flex-col items-center justify-center text-ink-4">
              <CheckCircle2 size={32} className="mb-3 opacity-40" />
              <p className="text-sm">{t('packed.selectOrder')}</p>
            </div>
          )}
      </div>
    </div>
  )
}
