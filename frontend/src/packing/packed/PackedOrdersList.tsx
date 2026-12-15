import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Home, Tag, TriangleAlert } from 'lucide-react'
import type { PackedOrder, PackedOrders } from '../../oms/types'
import { OrderCustomerCard } from '../../oms/OrderCards'
import { orderNumber } from '../orderDisplay'
import { useDateFormat } from '../../format/DateFormatProvider'
import { packedLabelText } from './packedLabel'
import { EntityHoverCard } from '../../entities/EntityHoverCard'

interface Props {
  packed: PackedOrders | null
  loading: boolean
  error: string
  // Whether the order goes out as an own delivery (no carrier label).
  isOwnDelivery: (entry: PackedOrder) => boolean
  selectedId: string | null
  nameFor: (userId: string) => string
  onSelect: (salesOrderId: string) => void
}

// The Packed tab's list: the orders packed on the days asked, newest
// first, each with when and by whom, and its label -- or that it has none
// yet. Over several days each says its day too.
export function PackedOrdersList({ packed, loading, error, isOwnDelivery, selectedId, nameFor, onSelect }: Props) {
  const { t } = useTranslation(['packing', 'common'])
  const dates = useDateFormat()
  const severalDays = Boolean(packed && packed.from !== packed.to)

  return (
    <>
      <ul className="flex-1 overflow-y-auto py-2" aria-label={t('packed.title')}>
        {loading && !packed && <li className="px-4 py-3 text-2xs text-ink-4">{t('common:status.loading')}</li>}
        {error && <li className="px-4 py-3 text-2xs text-danger">{error}</li>}
        {packed && packed.entries.length === 0 && <li className="px-4 py-3 text-2xs text-ink-4">{t('packed.empty')}</li>}
        {packed?.entries.map(entry => {
          const o = entry.sales_order
          const own = !entry.label && isOwnDelivery(entry)
          return (
            <li key={o.id} className="border-b border-line">
              <button type="button" aria-pressed={selectedId === o.id} onClick={() => onSelect(o.id)} data-testid="packed-order"
                className={clsx('w-full text-left px-4 py-3 transition-colors', selectedId === o.id ? 'bg-accent/10 ring-1 ring-inset ring-accent' : 'hover:bg-raised')}>
                <span className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-ink tabular-nums truncate">#{orderNumber(o)}</span>
                  <span className="text-2xs text-ink-4 tabular-nums">{severalDays ? dates.formatDateTime(entry.packed_at) : dates.formatTime(entry.packed_at)}</span>
                </span>
                <span className="block text-2xs text-ink-3 truncate"><OrderCustomerCard order={o} /> · <EntityHoverCard type="user" id={entry.packed_by}>{t('packed.by', { name: nameFor(entry.packed_by) })}</EntityHoverCard></span>
                <span className={clsx('mt-1 flex items-center gap-1 text-2xs', entry.label ? 'text-success' : own ? 'text-ink-3' : 'text-warning')}>
                  {entry.label ? <Tag size={10} aria-hidden /> : own ? <Home size={10} aria-hidden /> : <TriangleAlert size={10} aria-hidden />}
                  <span className="truncate">{entry.label
                    ? <EntityHoverCard type="shipment" id={entry.label.shipment_id}>{packedLabelText(entry.label)}</EntityHoverCard>
                    : own ? t('packed.ownDelivery') : t('packed.noLabel')}</span>
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </>
  )
}
