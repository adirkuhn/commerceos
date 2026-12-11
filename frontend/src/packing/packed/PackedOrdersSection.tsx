import { useCallback, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { CheckCircle2 } from 'lucide-react'
import { QueueViewTabs } from '../../oms/queueView/QueueViewTabs'
import type { QueueViewState } from '../../oms/queueView/useQueueView'
import { usePackedOrders } from '../../oms/hooks/usePackedOrders'
import { useOwnDeliveryCheck } from '../../deliveries/useOwnDelivery'
import { useQueryString } from '../../routing/useQueryState'
import { PackedOrdersList } from './PackedOrdersList'
import { PackedFilters } from './PackedFilters'
import type { PackedKind } from '../../oms/api'
import { PackedOrderPanel } from './PackedOrderPanel'

interface Props {
  token: string
  queueView: QueueViewState
  nameFor: (userId: string) => string
}

// The packing page's Packed tab: the packed orders of a day (?day=, today
// when absent) or a range (?day= to ?to=), regular or frozen only
// (?kind=), a search (?q=), and the one picked (?packed=; not ?order=,
// which starts packing) -- all in the URL.
export function PackedOrdersSection({ token, queueView, nameFor }: Props) {
  const { t } = useTranslation('packing')
  const [, setSearchParams] = useSearchParams()
  const [day] = useQueryString('day')
  const [to] = useQueryString('to')
  const [kindRaw] = useQueryString('kind')
  const [q] = useQueryString('q')
  const kind: PackedKind | null = kindRaw === 'regular' || kindRaw === 'frozen' ? kindRaw : null
  const [orderId, setOrderId] = useQueryString('packed', { history: 'push' })
  const { packed, loading, error, refresh } = usePackedOrders(token, { from: day, to, kind, q }, true)
  const ownDelivery = useOwnDeliveryCheck(token)
  const [panelError, setPanelError] = useState('')
  // Another filter: its list, nothing picked yet (one URL step; typing a
  // search replaces it instead of stacking a step per word).
  const refilter = useCallback((values: Record<string, string | null>, replace = false) => setSearchParams(prev => {
    const next = new URLSearchParams(prev)
    for (const [key, value] of Object.entries(values)) {
      if (value) next.set(key, value)
      else next.delete(key)
    }
    next.delete('packed')
    return next
  }, { replace }), [setSearchParams])
  const showDays = useCallback((from: string | null, to: string | null) => refilter({ day: from, to }), [refilter])
  const showKind = useCallback((k: PackedKind | null) => refilter({ kind: k }), [refilter])
  const search = useCallback((text: string) => refilter({ q: text.trim() || null }, true), [refilter])
  const entry = packed?.entries.find(e => e.sales_order.id === orderId) ?? null

  return (
    <div className="flex h-full">
      <div className="w-64 border-r border-line bg-sunken flex flex-col overflow-hidden shrink-0">
        <div className="px-4 py-3 border-b border-line">
          <h2 className="caps-label-widest text-2xs font-bold text-ink">{t('packed.title')}</h2>
          <p className="text-xs font-semibold text-figure tabular-nums mt-1">{t('packed.count', { count: packed?.total ?? 0 })}</p>
        </div>
        <QueueViewTabs state={queueView} />
        <PackedFilters filter={{ from: day, to, kind, q: q ?? '' }} listedFrom={packed?.from ?? day} listedTo={packed?.to ?? to ?? day}
          onDays={showDays} onKind={showKind} onSearch={search} />
        <PackedOrdersList
          packed={packed} loading={loading} error={error} isOwnDelivery={e => ownDelivery(e.sales_order)}
          selectedId={orderId} nameFor={nameFor}
          onSelect={id => { setPanelError(''); setOrderId(id) }}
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
