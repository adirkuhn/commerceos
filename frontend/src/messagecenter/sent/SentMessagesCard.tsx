import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../../auth/AuthContext'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useResource } from '../../routing/useResource'
import * as api from '../api'
import { sentListPath, sentMessagePath, type SentListFilter } from '../messageCenterPaths'
import { ChannelBadge, OrderLink, SentStatus } from './sentParts'
import { PACKING_CHANGES_TRIGGER, SendPackingMessageAgain } from './SendPackingMessageAgain'

const SHOWN = 10

export type SentMessagesFilter = { sales_order_id: string } | { customer_id: string }

interface Props {
  filter: SentMessagesFilter
  // Changing it reads the messages again (e.g. after erasing them).
  version?: number
  // Actions shown next to the title (the customer's export / erase).
  actions?: ReactNode
  className?: string
}

// SentMessagesCard lists the latest emails and WhatsApp messages about one
// sales order or to one customer: when, how, what, to whom and whether it
// went. Each opens in the Message Center's Sent list (its own URL); "See
// all" opens that list filtered the same way. The messages themselves get
// no hover card, and the page's own record is not linked back to itself
// (an order's messages link no order; a customer's link their orders).
export function SentMessagesCard({ filter, version = 0, actions, className = 'rounded-xl border border-line p-4 space-y-2 text-xs' }: Props) {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const { formatDateTime } = useDateFormat()
  const listFilter: SentListFilter = filter
  const key = 'sales_order_id' in filter ? `o:${filter.sales_order_id}` : `c:${filter.customer_id}`
  const { data, error, loading } = useResource(
    () => api.listSentEmails(token ?? '', { ...listFilter, page: 1, per_page: SHOWN }),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- key stands for the filter
    [token, key, version],
  )
  const forCustomer = 'customer_id' in filter
  // An order's packing changes message can be sent again (once, on its latest).
  const resendId = !forCustomer && data?.items.find(e => e.trigger_subject === PACKING_CHANGES_TRIGGER)?.id

  return (
    <section className={className}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-ink">{t('sent.card.title')}</h3>
        <div className="flex flex-wrap items-center gap-2">
          {actions}
          <Link to={sentListPath(listFilter)} className="font-medium text-accent hover:underline">{t('sent.card.seeAll')}</Link>
        </div>
      </div>
      {loading && <p className="text-ink-4">{t('common:status.loading')}</p>}
      {error && <p role="alert" className="text-danger">{error}</p>}
      {data && data.items.length === 0 && <p className="text-ink-4">{t('sent.card.empty')}</p>}
      {data && data.items.length > 0 && (
        <ul className="divide-y divide-line/60">
          {data.items.map(e => (
            <li key={e.id} className="py-1.5 flex justify-between gap-3">
              <div className="min-w-0">
                <Link to={sentMessagePath(e.id)} className="block truncate text-ink hover:underline">{e.subject || '—'}</Link>
                <p className="text-2xs text-ink-4 truncate">
                  <ChannelBadge channel={e.channel} />
                  {' · '}{formatDateTime(e.created_at)}
                  {e.recipient && <> · {e.recipient}</>}
                  {forCustomer && e.sales_order_id && <> · <OrderLink e={e} /></>}
                </p>
              </div>
              <span className="shrink-0 text-2xs flex flex-col items-end gap-0.5">
                <SentStatus e={e} compact />
                {e.id === resendId && 'sales_order_id' in filter && <SendPackingMessageAgain salesOrderId={filter.sales_order_id} />}
              </span>
            </li>
          ))}
        </ul>
      )}
      {data && data.total > data.items.length && (
        <p className="text-2xs text-ink-4">{t('sent.card.more', { shown: data.items.length, total: data.total })}</p>
      )}
    </section>
  )
}
