import clsx from 'clsx'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLink, Undo2 } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import Pagination from '../components/common/Pagination'
import { LIST_TOOLBAR, LIST_TOOLBAR_INLINE, LIST_TOOLBAR_ROW } from '../components/common/listToolbar'
import { EntityLink } from '../entities/EntityLink'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listSalesChannels } from '../integrations/api/salesChannels'
import type { SalesChannel } from '../integrations/types'
import { RefundDispatchDetails, RefundStateBadge } from '../oms/RefundDispatchStatus'
import { RefundActions } from '../oms/refunds/RefundActions'
import { NO_ROUTE, REFUND_ROUTES, refundRouteLabel } from '../oms/refunds/refundRoutes'
import { useRefundsToPay } from '../oms/refunds/useRefundsToPay'
import type { RefundToPay, RefundToPayState } from '../oms/types'
import { useQueryEnum, useQueryPage, useQueryString } from '../routing/useQueryState'

export const REFUNDS_TO_PAY_PAGE_SIZE = 50
const STATES = ['all', 'by_hand', 'failed', 'check_by_hand', 'pending'] as const
type StateFilter = typeof STATES[number]

// Refunds to pay (#295 part 2): every refund a customer is still owed --
// waiting to be sent, to pay by hand, failed or to check by hand -- across
// the shop's orders, newest first. Each row links its order (and, for a
// WooCommerce order, the order in the shop's admin) and offers what can be
// done with it (RefundActions). Filters live in the URL: ?state, ?route,
// ?channel, ?page.
export default function RefundsToPay() {
  const { t } = useTranslation(['orders', 'common'])
  const { token } = useAuth()
  const [state, setState] = useQueryEnum<StateFilter>('state', STATES, 'all', { resets: ['page'] })
  const [route, setRoute] = useQueryString('route', { resets: ['page'] })
  const [channel, setChannel] = useQueryString('channel', { resets: ['page'] })
  const [page, setPage] = useQueryPage()
  const { list, loading, error, reload } = useRefundsToPay(token ?? '', {
    states: state === 'all' ? undefined : [state as RefundToPayState],
    route: route ?? undefined, salesChannelId: channel ?? undefined, page, perPage: REFUNDS_TO_PAY_PAGE_SIZE,
  })
  const [channels, setChannels] = useState<SalesChannel[]>([])
  useEffect(() => {
    if (!token) return
    listSalesChannels(token).then(setChannels).catch((err: unknown) => { console.warn('refunds to pay: sales channels', err) })
  }, [token])

  const all = list.by_state.pending + list.by_state.by_hand + list.by_state.failed + list.by_state.check_by_hand
  const count = (s: StateFilter) => (s === 'all' ? all : list.by_state[s])
  const select = 'px-2 py-1.5 rounded-lg border border-line bg-surface text-xs text-ink'

  return (
    <div className="flex flex-col h-full">
      <div className={LIST_TOOLBAR}>
        <div className={clsx('flex items-center gap-2', LIST_TOOLBAR_ROW)}>
          <Undo2 size={14} className="text-warning" aria-hidden />
          <span className="text-xs text-ink-4">{t('refundsToPay.count', { count: list.total })}</span>
        </div>
        <div className={clsx('flex flex-wrap items-center gap-2', LIST_TOOLBAR_ROW)}>
          <div role="group" aria-label={t('refundsToPay.stateFilter')} className="flex flex-wrap gap-1">
            {STATES.map(s => (
              <button key={s} type="button" aria-pressed={state === s} onClick={() => setState(s)}
                className={clsx('px-2.5 py-1 rounded-full text-2xs font-medium border transition-colors',
                  state === s ? 'border-accent bg-accent/10 text-accent' : 'border-line text-ink-3 hover:bg-hover')}>
                {s === 'all' ? t('refundsToPay.allStates') : t(`refunds.dispatch.${s}`)}
                <span className="ml-1 tabular-nums text-ink-4">{count(s)}</span>
              </button>
            ))}
          </div>
          <label className="sr-only" htmlFor="refunds-route">{t('refundsToPay.routeFilter')}</label>
          <select id="refunds-route" value={route ?? ''} onChange={e => setRoute(e.target.value || null)} className={select}>
            <option value="">{t('refundsToPay.allRoutes')}</option>
            {REFUND_ROUTES.map(r => <option key={r} value={r}>{refundRouteLabel(r)}</option>)}
            <option value={NO_ROUTE}>{refundRouteLabel('')}</option>
          </select>
          <label className="sr-only" htmlFor="refunds-channel">{t('refundsToPay.channelFilter')}</label>
          <select id="refunds-channel" value={channel ?? ''} onChange={e => setChannel(e.target.value || null)} className={select}>
            <option value="">{t('refundsToPay.allChannels')}</option>
            {channels.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </div>
        {error && <span role="alert" className={clsx('text-xs text-danger ml-auto', LIST_TOOLBAR_INLINE)}>{error}</span>}
      </div>

      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className="px-3 py-2.5 text-left font-medium caps-label text-ink-4">{t('refundsToPay.colOrder')}</th>
              <th className="px-3 py-2.5 text-left font-medium caps-label text-ink-4">{t('refundsToPay.colCustomer')}</th>
              <th className="px-3 py-2.5 text-left font-medium caps-label text-ink-4">{t('refundsToPay.colItem')}</th>
              <th className="px-3 py-2.5 text-right font-medium caps-label text-ink-4">{t('refundsToPay.colAmount')}</th>
              <th className="px-3 py-2.5 text-left font-medium caps-label text-ink-4">{t('refundsToPay.colPayment')}</th>
              <th className="px-3 py-2.5 text-left font-medium caps-label text-ink-4">{t('refundsToPay.colState')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {loading && list.refunds.length === 0 && (
              <tr><td colSpan={6} className="px-4 py-6 text-center text-ink-4">{t('common:status.loading')}</td></tr>
            )}
            {!loading && list.refunds.length === 0 && (
              <tr><td colSpan={6} className="px-4 py-6 text-center text-ink-4">{t('refundsToPay.empty')}</td></tr>
            )}
            {list.refunds.map(r => <RefundRow key={r.refund.id} row={r} onChanged={reload} />)}
          </tbody>
        </table>
        <div className="px-5 py-3">
          <Pagination page={page} pageSize={REFUNDS_TO_PAY_PAGE_SIZE} totalItems={list.total} onPageChange={setPage} />
        </div>
      </div>
    </div>
  )
}

function RefundRow({ row, onChanged }: { row: RefundToPay; onChanged: () => unknown }) {
  const { t } = useTranslation('orders')
  const { formatDateTime } = useDateFormat()
  const r = row.refund
  const link = 'text-accent hover:underline'
  return (
    <tr className="align-top" data-testid={`refund-${r.id}`}>
      <td className="px-3 py-2.5">
        <p className="font-medium text-ink">
          <EntityLink type="order" id={r.sales_order_id} className={link}>#{row.order_number}</EntityLink>
        </p>
        <p className="text-2xs text-ink-4">{t('refundsToPay.refundedOn', { date: formatDateTime(r.created_at) })}</p>
        {row.shop_order_url && (
          <a href={row.shop_order_url} target="_blank" rel="noreferrer noopener" className={clsx('inline-flex items-center gap-1 text-2xs', link)}>
            <ExternalLink size={11} aria-hidden /> {t('refundsToPay.openInShop')}
          </a>
        )}
      </td>
      <td className="px-3 py-2.5 text-ink-2">
        {row.customer_id
          ? <EntityLink type="customer" id={row.customer_id} className={link}>{row.customer_name || t('refundsToPay.noName')}</EntityLink>
          : row.customer_name || t('refundsToPay.noName')}
      </td>
      <td className="px-3 py-2.5 text-ink-2">
        <p>{r.quantity > 1 ? `${r.quantity} × ${r.item_name}` : r.item_name}</p>
        {r.reason && <p className="text-2xs text-ink-4">{r.reason}</p>}
      </td>
      <td className="px-3 py-2.5 text-right">
        <Money minor={r.amount_minor_units} currency={r.currency_code} className="font-medium text-ink" />
      </td>
      <td className="px-3 py-2.5 text-ink-3">
        <p>{row.payment_method || t('refundsToPay.unknownPayment')}</p>
        <p className="text-2xs text-ink-4">{[refundRouteLabel(r.route ?? ''), row.sales_channel_name].filter(Boolean).join(' · ')}</p>
      </td>
      <td className="px-3 py-2.5 space-y-1 min-w-56">
        <RefundStateBadge refund={r} />
        <RefundDispatchDetails refund={r} showRoute={false} />
        <RefundActions refund={r} customerName={row.customer_name} onChanged={onChanged} />
      </td>
    </tr>
  )
}
